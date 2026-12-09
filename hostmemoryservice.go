package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/packstring/packstring/internal/configstore"
	"github.com/packstring/packstring/internal/diagnose"
	"github.com/packstring/packstring/internal/estimator"
	"github.com/packstring/packstring/internal/gpu"
	"github.com/packstring/packstring/internal/hostmem"
	"github.com/packstring/packstring/internal/lanes"
	"github.com/packstring/packstring/internal/library"
	"github.com/packstring/packstring/internal/logstore"
	"github.com/packstring/packstring/internal/procs"
	"github.com/packstring/packstring/internal/supervisor"
)

type serverProcess struct {
	PID         int
	CommandLine string
}

func (s *LanesService) commitStatus() *hostmem.CommitResult {
	if s == nil || s.hostProbe == nil {
		return nil
	}
	stats, err := s.hostProbe.Commit()
	if err != nil {
		return nil
	}
	result := hostmem.Check(stats, 0, 0, hostmem.SmallPageFileMiB<<20)
	return &result
}

func (s *LanesService) commitStats() (hostmem.CommitStats, bool) {
	if s == nil || s.hostProbe == nil {
		return hostmem.CommitStats{}, false
	}
	stats, err := s.hostProbe.Commit()
	return stats, err == nil && stats.CommitLimitBytes > 0
}

func (s *LanesService) ramPoolMiB() (int, bool) {
	stats, ok := s.commitStats()
	if !ok {
		return 0, false
	}
	headroom := hostmem.DefaultRAMHeadroomMiB
	if s.settings != nil && s.settings.get().RAMHeadroomMiB > 0 {
		headroom = uint64(s.settings.get().RAMHeadroomMiB)
	}
	return int(hostmem.CommitPoolMiB(stats, headroom)), true
}

func (s *LanesService) physicalRAMMiB() (int, bool) {
	stats, ok := s.commitStats()
	if !ok {
		return 0, false
	}
	return int(stats.PhysicalTotalBytes >> 20), true
}

func hostmemMappedFits(s *LanesService, mappedMiB int) bool {
	stats, ok := s.commitStats()
	if !ok {
		return true // Linux and older agents have no Windows physical-RAM probe.
	}
	headroom := hostmem.DefaultRAMHeadroomMiB
	if s.settings != nil && s.settings.get().RAMHeadroomMiB > 0 {
		headroom = uint64(s.settings.get().RAMHeadroomMiB)
	}
	return hostmem.MappedFitsPhysical(stats, headroom, uint64(max(mappedMiB, 0)))
}

func hostmemLockedFits(s *LanesService, lockedMiB int) bool {
	stats, ok := s.commitStats()
	if !ok {
		return true
	}
	headroom := hostmem.DefaultRAMHeadroomMiB
	if s.settings != nil && s.settings.get().RAMHeadroomMiB > 0 {
		headroom = uint64(s.settings.get().RAMHeadroomMiB)
	}
	return hostmem.LockedFits(stats, headroom, uint64(max(lockedMiB, 0)))
}

type commitEstimator interface {
	commitEstimate(id string) (estimator.Result, error)
}

func (s *LanesService) checkCommitBeforeLoad(id string) error {
	estimator, ok := any(s.models).(commitEstimator)
	if !ok || s.hostProbe == nil {
		return nil
	}
	prediction, err := estimator.commitEstimate(id)
	if err != nil || prediction.CommitMiB <= 0 {
		return nil
	}
	stats, err := s.hostProbe.Commit()
	if err != nil {
		return nil
	}
	result := hostmem.Check(stats, uint64(prediction.CommitMiB)<<20,
		hostmem.CommitMarginMiB<<20,
		hostmem.SmallPageFileMiB<<20)
	if result.Warning != "" {
		logEvent(id, logstore.Warn, "Windows memory check: %s", result.Warning)
	}
	if result.State == hostmem.CommitBlock {
		return fmt.Errorf("%s: %s (need %.1f GiB including margin, only %.1f GiB available)", id, result.Warning, float64(result.RequiredBytes)/(1<<30), float64(result.AvailableBytes)/(1<<30))
	}
	return nil
}

func (m *ModelsService) commitEstimate(id string) (estimator.Result, error) {
	if m == nil {
		return estimator.Result{}, nil
	}
	d, err := m.loadConfig()
	if err != nil {
		return estimator.Result{}, err
	}
	models, err := configstore.Models(d.Text)
	if err != nil {
		return estimator.Result{}, err
	}
	for _, model := range models {
		if model.ID != id {
			continue
		}
		command := lanes.Parse(lanes.Expand(model.Cmd, model.ID, model.Macros, configstore.GlobalMacros(d.Text)))
		if command.Model == "" {
			return estimator.Result{}, nil
		}
		ctx := command.Ctx
		if ctx <= 0 {
			ctx = defaultCtx
		}
		split, ok := profileSplit(command.TensorSplit)
		if !ok {
			return estimator.Result{}, fmt.Errorf("%s has an invalid tensor split", id)
		}
		result, err := estimator.Estimate(estimator.Request{
			Model: command.Model, MMProj: command.MMProj, Ctx: ctx, KVTypeK: profileKV(command.KV), KVTypeV: profileKV(command.KVV),
			FlashAttn: command.FlashAttn != "off", Split: split, Backend: library.FrameworkOf(command.Binary), LoadMode: command.LoadMode,
			Parallel: command.Parallel, CacheRam: command.CacheRam, CacheRamSet: command.HasCacheRam(), CPUExperts: command.CPUMoEAll,
			CPUExpertLayers: command.CPUMoE, OverrideTensor: command.OverrideTensor,
		})
		if err != nil {
			return estimator.Result{}, err
		}
		return result, nil
	}
	return estimator.Result{}, fmt.Errorf("%s isn't in config.yaml", id)
}

func (s *LanesService) serverProcesses(root int) []serverProcess {
	return s.serverProcessesContext(context.Background(), root)
}

func (s *LanesService) serverProcessesContext(ctx context.Context, root int) []serverProcess {
	if s == nil || s.sup == nil {
		return nil
	}
	if remote := s.sup.deviceClient(); remote != nil {
		rows, err := remote.LlamaServerProcesses(ctx)
		if err != nil {
			return nil
		}
		out := make([]serverProcess, 0, len(rows))
		for _, row := range rows {
			out = append(out, serverProcess{PID: row.PID, CommandLine: row.CommandLine})
		}
		return out
	}
	all, err := procs.Snapshot()
	if err != nil || root <= 0 {
		return nil
	}
	var out []serverProcess
	for pid, process := range all {
		if !strings.EqualFold(process.Exe, "llama-server.exe") || !procs.IsDescendant(all, pid, root) {
			continue
		}
		line := procs.CommandLine(pid)
		if line != "" {
			out = append(out, serverProcess{PID: pid, CommandLine: line})
		}
	}
	return out
}

func sameModelCommand(line, model string) bool {
	line = strings.ToLower(strings.ReplaceAll(line, "/", "\\"))
	model = strings.ToLower(strings.ReplaceAll(model, "/", "\\"))
	return model != "" && strings.Contains(line, model)
}

// SampleIO keeps the service-mode probe inside the service account, where it
// can query its own llama-server children. Desktop mode uses the local probe.
func (s *LanesService) SampleIO(pids []int) (map[int]hostmem.ProcessIO, error) {
	return s.SampleIOContext(context.Background(), pids)
}

func (s *LanesService) SampleIOContext(ctx context.Context, pids []int) (map[int]hostmem.ProcessIO, error) {
	if s == nil {
		return nil, hostmem.ErrUnsupported
	}
	var rows []hostmem.ProcessIO
	var err error
	if s.sup != nil {
		if remote := s.sup.deviceClient(); remote != nil {
			rows, err = remote.ProcessIO(ctx, pids)
		} else if s.ioProbe != nil {
			return s.ioProbe.SampleIO(pids)
		} else {
			return nil, hostmem.ErrUnsupported
		}
	} else if s.ioProbe != nil {
		return s.ioProbe.SampleIO(pids)
	} else {
		return nil, hostmem.ErrUnsupported
	}
	if err != nil {
		return nil, err
	}
	out := make(map[int]hostmem.ProcessIO, len(rows))
	for _, row := range rows {
		out[row.PID] = row
	}
	return out, nil
}

func (s *LanesService) runningServerPIDs(models []configstore.ModelSummary, global map[string]string, states map[string]string, root int) map[string]int {
	return s.runningServerPIDsContext(context.Background(), models, global, states, root)
}

func (s *LanesService) runningServerPIDsContext(ctx context.Context, models []configstore.ModelSummary, global map[string]string, states map[string]string, root int) map[string]int {
	if s == nil || states == nil {
		return nil
	}
	servers := s.serverProcessesContext(ctx, root)
	if len(servers) == 0 {
		return nil
	}
	ids := map[string]int{}
	for _, model := range models {
		if states[model.ID] != "ready" && states[model.ID] != "starting" {
			continue
		}
		command := lanes.Parse(lanes.Expand(model.Cmd, model.ID, model.Macros, global))
		for _, server := range servers {
			if sameModelCommand(server.CommandLine, command.Model) {
				ids[model.ID] = server.PID
				break
			}
		}
	}
	return ids
}

func (s *LanesService) measureHostMemory(models []configstore.ModelSummary, global map[string]string, states map[string]string, root int) {
	if s == nil || s.sup == nil || s.hostProbe == nil || states == nil {
		return
	}
	ids := s.runningServerPIDs(models, global, states, root)
	if len(ids) == 0 {
		return
	}
	measurements := map[int]hostmem.ProcessMemory{}
	if remote := s.sup.deviceClient(); remote != nil {
		pids := make([]int, 0, len(ids))
		for _, pid := range ids {
			pids = append(pids, pid)
		}
		rows, err := remote.ProcessMemory(context.Background(), pids)
		if err == nil {
			for _, row := range rows {
				measurements[row.PID] = row
			}
		}
	} else {
		for _, pid := range ids {
			if row, err := s.hostProbe.Process(pid); err == nil {
				measurements[pid] = row
			}
		}
	}
	if len(measurements) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil {
		s.host = map[string]hostmem.ProcessMemory{}
	}
	if s.hostSeries == nil {
		s.hostSeries = map[string][]hostmem.ProcessMemory{}
	}
	for id, pid := range ids {
		row, ok := measurements[pid]
		if !ok {
			continue
		}
		if previous, exists := s.host[id]; !exists || previous.PID != row.PID {
			// Do not compare a new llama-server with the previous process's
			// shared-memory counter.
			s.hostSeries[id] = nil
		}
		s.host[id] = row
		series := append(s.hostSeries[id], row)
		if len(series) > 5 {
			series = series[len(series)-5:]
		}
		s.hostSeries[id] = series
	}
}

func (s *LanesService) thrashWatch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sampleThrash(ctx)
		}
	}
}

func (s *LanesService) sampleThrash(ctx context.Context) {
	if s == nil || s.sup == nil || s.thrashSampler == nil {
		return
	}
	info := s.sup.Info()
	if info.State != supervisor.Running {
		s.clearThrash()
		return
	}
	state, err := s.runningCtx(ctx, info.URL)
	if err != nil {
		return
	}
	if state == nil {
		s.clearThrash()
		return
	}
	doc, err := configstore.New(info.Config).Load()
	if err != nil {
		return
	}
	models, err := configstore.Models(doc.Text)
	if err != nil {
		return
	}
	global := configstore.GlobalMacros(doc.Text)
	// Only ready models: a load reads the whole file and would look like thrash.
	ready := make(map[string]string, len(state))
	for id, st := range state {
		if st == "ready" {
			ready[id] = st
		}
	}
	ids := s.runningServerPIDsContext(ctx, models, global, ready, info.PID)
	pids := make([]int, 0, len(ids))
	modelByPID := make(map[int]string, len(ids))
	for id, pid := range ids {
		pids = append(pids, pid)
		modelByPID[pid] = id
	}
	events, err := s.thrashSampler.TickContext(ctx, pids, time.Now())
	if err != nil {
		return
	}
	active := map[string]bool{}
	for id, pid := range ids {
		if s.thrashSampler.Thrashing(pid) {
			active[id] = true
		}
	}
	s.mu.Lock()
	s.thrash = active
	s.mu.Unlock()
	for _, event := range events {
		id := modelByPID[event.PID]
		if id == "" {
			continue
		}
		if event.Started {
			logEvent(id, logstore.Warn, "%s is reading from disk constantly; lookup tables may need --lazy-mode off, fewer CPU experts or fewer concurrent models", id)
		} else if event.Cleared {
			logEvent(id, logstore.Info, "%s disk-read warning cleared", id)
		}
	}
}

func (s *LanesService) clearThrash() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.thrash = map[string]bool{}
	s.mu.Unlock()
	if s.thrashSampler != nil {
		_, _ = s.thrashSampler.Tick(nil, time.Now())
	}
}

func (s *LanesService) addHostMemory(v *lanes.View, gpus []gpu.GPU, diagnoses *map[string]diagnose.Diagnosis) {
	s.mu.Lock()
	current := map[string]hostmem.ProcessMemory{}
	series := map[string][]hostmem.ProcessMemory{}
	for id, row := range s.host {
		current[id] = row
		series[id] = append([]hostmem.ProcessMemory(nil), s.hostSeries[id]...)
	}
	s.mu.Unlock()
	byLUID := map[string]gpu.GPU{}
	for _, g := range gpus {
		byLUID[strings.ToLower(g.LUID)] = g
	}
	add := func(m *lanes.Model) {
		row, ok := current[m.ID]
		if !ok || (m.State != "ready" && m.State != "starting") {
			return
		}
		host := &lanes.HostMemory{PrivateMiB: bytesMiB(row.PrivateBytes), WorkingSetMiB: bytesMiB(row.WorkingSetBytes)}
		warning := s.sharedDiagnosis(row, series[m.ID])
		for _, shared := range row.Shared {
			physical, found := byLUID[strings.ToLower(shared.LUID)]
			identity := gpu.Identity{Name: shared.LUID}
			if found {
				identity = gpu.IdentityOf(physical)
			}
			miB := bytesMiB(shared.SharedBytes)
			growing := false
			for _, item := range warning {
				if strings.EqualFold(item.Adapter, identity.Name) {
					growing = item.Growing
					break
				}
			}
			host.SharedMiB += miB
			host.Shared = append(host.Shared, lanes.MemoryGPU{Device: "shared", GPU: identity, SharedMiB: miB})
			host.SharedGrowing = host.SharedGrowing || growing
		}
		m.HostMemory = host
		if d, ok := diagnose.SharedMemoryWarning(diagnose.Input{Model: m.ID, Shared: warning}); ok && (*diagnoses)[m.ID].Cause == "" {
			(*diagnoses)[m.ID] = d
		}
	}
	for i := range v.Lanes {
		for j := range v.Lanes[i].Models {
			add(&v.Lanes[i].Models[j])
		}
	}
	for i := range v.Split {
		add(&v.Split[i])
	}
	for i := range v.Unpinned {
		add(&v.Unpinned[i])
	}
	s.addThrashWarnings(v)
}

func (s *LanesService) addThrashWarnings(v *lanes.View) {
	if s == nil || v == nil {
		return
	}
	s.mu.Lock()
	active := make(map[string]bool, len(s.thrash))
	for id, on := range s.thrash {
		active[id] = on
	}
	s.mu.Unlock()
	add := func(m *lanes.Model) {
		if active[m.ID] {
			m.ThrashWarning = thrashWarning(m.Cmd)
		}
	}
	for i := range v.Lanes {
		for j := range v.Lanes[i].Models {
			add(&v.Lanes[i].Models[j])
		}
	}
	for i := range v.Split {
		add(&v.Split[i])
	}
	for i := range v.Unpinned {
		add(&v.Unpinned[i])
	}
}

func thrashWarning(command lanes.Cmd) string {
	if command.Model == "" {
		return "The model is reading from disk constantly. Try fewer concurrent models."
	}
	storage := library.StorageForPath(command.Model)
	warning := "The model is reading from disk constantly. If it uses lookup tables, try --lazy-mode off; try fewer CPU experts or fewer concurrent models."
	if advice := library.StorageWarning(storage, command.LazyMode, command.CPUMoE); advice != "" {
		warning += " " + advice
	} else if storage.Kind != library.StorageNVMeSSD {
		warning += " Move the model to an NVMe drive if possible."
	}
	return warning
}

func (s *LanesService) sharedDiagnosis(row hostmem.ProcessMemory, series []hostmem.ProcessMemory) []diagnose.Shared {
	growth := hostmem.SharedGrowth(series)
	byLUID := map[string]gpu.GPU{}
	for _, g := range s.gpuInfo() {
		byLUID[strings.ToLower(g.LUID)] = g
	}
	out := make([]diagnose.Shared, 0, len(row.Shared))
	for _, shared := range row.Shared {
		name := shared.LUID
		if g, ok := byLUID[strings.ToLower(shared.LUID)]; ok {
			name = g.Name
		}
		out = append(out, diagnose.Shared{Adapter: name, MiB: bytesMiB(shared.SharedBytes), Growing: growth[shared.LUID] > 0})
	}
	return out
}

func bytesMiB(bytes uint64) int { return int(bytes >> 20) }
