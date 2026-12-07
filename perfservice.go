package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/packstring/packstring/internal/companion"
	"github.com/packstring/packstring/internal/energy"
	"github.com/packstring/packstring/internal/gpu"
	"github.com/packstring/packstring/internal/metrics"
	"github.com/packstring/packstring/internal/perf"
	"github.com/packstring/packstring/internal/supervisor"
	"github.com/packstring/packstring/internal/swapclient"
)

const (
	perfWindowSize = 15 * time.Minute
	perfMaxRecords = 500
)

// PerfRequest is one completed request, with rates calculated from the
// llama-server timing lines.
type PerfRequest struct {
	Slot                      int       `json:"slot"`
	Task                      int       `json:"task"`
	PromptTokens              int       `json:"promptTokens"`
	PromptMS                  float64   `json:"promptMs"`
	PromptTokensPerSecond     float64   `json:"promptTokensPerSecond"`
	GeneratedTokens           int       `json:"generatedTokens"`
	GenerationMS              float64   `json:"generationMs"`
	GenerationTokensPerSecond float64   `json:"generationTokensPerSecond"`
	PromptProcessingMS        float64   `json:"promptProcessingMs"`
	ArrivedAt                 time.Time `json:"arrivedAt"`
}

// PerfWindow contains request rates for a fixed recent period.
type PerfWindow struct {
	Requests                         int     `json:"requests"`
	PromptTokens                     int     `json:"promptTokens"`
	GeneratedTokens                  int     `json:"generatedTokens"`
	RequestsPerMinute                float64 `json:"requestsPerMinute"`
	PromptAverageTokensPerSecond     float64 `json:"promptAverageTokensPerSecond"`
	PromptP50TokensPerSecond         float64 `json:"promptP50TokensPerSecond"`
	PromptP95TokensPerSecond         float64 `json:"promptP95TokensPerSecond"`
	GenerationAverageTokensPerSecond float64 `json:"generationAverageTokensPerSecond"`
	GenerationP50TokensPerSecond     float64 `json:"generationP50TokensPerSecond"`
	GenerationP95TokensPerSecond     float64 `json:"generationP95TokensPerSecond"`
	PromptProcessingAverageMS        float64 `json:"promptProcessingAverageMs"`
	// Running is how many of Requests are still generating. They count at
	// their generation speed so far; prompt figures come only from finished
	// requests (llama-server reports prompt time when a request ends).
	Running int `json:"running"`
}

// PerfEnergy is GPU-only energy attributed to a model or the whole window.
// Source says whether Packstring read an energy counter or integrated power.
type PerfEnergy struct {
	EnergyJoules                  float64 `json:"energyJoules"`
	EnergyKWh                     float64 `json:"energyKWh"`
	EnergyAvailable               bool    `json:"energyAvailable"`
	EnergySource                  string  `json:"energySource,omitempty"`
	Currency                      string  `json:"currency,omitempty"`
	GeneratedTokens               int     `json:"generatedTokens"`
	AverageTokensPerWatt          float64 `json:"averageTokensPerWatt"`
	Cost                          float64 `json:"cost,omitempty"`
	CostPerMillionGeneratedTokens float64 `json:"costPerMillionGeneratedTokens,omitempty"`
}

// PerfPoint is a request-sized point for the two sparklines.
type PerfPoint struct {
	At                        time.Time `json:"at"`
	PromptTokensPerSecond     float64   `json:"promptTokensPerSecond"`
	GenerationTokensPerSecond float64   `json:"generationTokensPerSecond"`
}

// PerfModel is the live and recent view for one running model.
type PerfModel struct {
	ID                   string       `json:"id"`
	Name                 string       `json:"name"`
	LastRequest          *PerfRequest `json:"lastRequest"`
	OneMinute            PerfWindow   `json:"oneMinute"`
	FifteenMinutes       PerfWindow   `json:"fifteenMinutes"`
	BusySlots            int          `json:"busySlots"`
	TotalSlots           int          `json:"totalSlots"`
	SlotsKnown           bool         `json:"slotsKnown"`
	Series               []PerfPoint  `json:"series"`
	Live                 []PerfLive   `json:"live"`  // requests generating right now
	State                string       `json:"state"` // llama-swap's: "starting" while loading, "ready", "stopping", …
	OneMinuteEnergy      PerfEnergy   `json:"oneMinuteEnergy"`
	FifteenMinutesEnergy PerfEnergy   `json:"fifteenMinutesEnergy"`
}

// PerfLive is a request still generating, from llama-server's progress line
// (printed about every 3 seconds).
type PerfLive struct {
	Slot                   int     `json:"slot"`
	Task                   int     `json:"task"`
	Generated              int     `json:"generated"`
	TokensPerSecond        float64 `json:"tokensPerSecond"`        // last 3 seconds
	AverageTokensPerSecond float64 `json:"averageTokensPerSecond"` // since it started generating
}

// perfLiveMaxAge drops progress that has stopped arriving (cancelled or
// crashed requests): lines come every ~3 s and the page polls every 2 s.
const perfLiveMaxAge = 7 * time.Second

// PerfView is returned by the Performance page's polling call.
type PerfView struct {
	Models  []PerfModel  `json:"models"`
	GPUs    []gpu.GPU    `json:"gpus,omitempty"`
	Samples []gpu.Sample `json:"samples,omitempty"`
	// LlamaSwapGPUs contains optional v278 GPU-only gauges. They remain
	// separate from Packstring's own adapter samples because a stable PCI/UUID
	// label is not available from every Windows adapter provider.
	LlamaSwapGPUs []metrics.GPU `json:"llamaSwapGPUs,omitempty"`
	Error         string        `json:"error"`
	// Now is when this view was made. The charts measure "minutes ago" from
	// it, so they agree with the request times whatever the page's clock says.
	Now             time.Time  `json:"now"`
	Energy          PerfEnergy `json:"energy"` // last 15 minutes
	OneMinuteEnergy PerfEnergy `json:"oneMinuteEnergy"`
}

type PerfService struct {
	sup      *SupervisorService
	gpus     *GPUService
	power    *PowerService
	lanes    *LanesService
	settings *settingsStore

	mu      sync.Mutex
	records map[string][]perf.Record
	parsers map[string]*perf.Parser
	energy  map[string][]energy.Sample
	now     func() time.Time
}

func NewPerfService(sup *SupervisorService) *PerfService {
	return &PerfService{sup: sup, records: map[string][]perf.Record{}, parsers: map[string]*perf.Parser{}, energy: map[string][]energy.Sample{}, now: time.Now}
}

func (s *PerfService) setGPUService(gpus *GPUService)      { s.gpus = gpus }
func (s *PerfService) setPowerService(power *PowerService) { s.power = power }
func (s *PerfService) setLanesService(lanes *LanesService) { s.lanes = lanes }
func (s *PerfService) setSettings(settings *settingsStore) { s.settings = settings }

// acceptLogLine consumes the existing model log stream. llama-swap's own
// activity API could replace this log parsing in the future.
func (s *PerfService) acceptLogLine(model, line string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	parser := s.parsers[model]
	if parser == nil {
		parser = perf.NewParser()
		s.parsers[model] = parser
	}
	record, ok := parser.Add(model, line, at)
	if !ok {
		return
	}
	s.records[model] = append(s.records[model], record)
	s.trimLocked(model)
}

func (s *PerfService) trimLocked(model string) {
	rows := s.records[model]
	cut := s.now().Add(-perfWindowSize)
	rows = slicesDeleteBefore(rows, cut)
	if over := len(rows) - perfMaxRecords; over > 0 {
		clear(rows[:over]) // don't keep dropped records' strings alive
		rows = rows[over:]
	}
	s.records[model] = rows
}

// Get returns recent timings and current slot occupancy. Waiting requests are
// not exposed by llama-server, so this view intentionally does not invent a
// queue length.
func (s *PerfService) Get() PerfView {
	now := s.now()
	physicalGPUs, samples := s.sampleGPUData()
	s.captureEnergy(physicalGPUs, samples, now)
	models, err := s.running()
	s.mu.Lock()
	byID := make(map[string][]perf.Record, len(s.records))
	for id, rows := range s.records {
		byID[id] = append([]perf.Record(nil), rows...)
	}
	liveByID := map[string][]PerfLive{}
	for id, parser := range s.parsers {
		for _, p := range parser.Live(now, perfLiveMaxAge) {
			liveByID[id] = append(liveByID[id], PerfLive{Slot: p.Slot, Task: p.Task, Generated: p.Generated, TokensPerSecond: p.TokensPerSecond, AverageTokensPerSecond: p.AverageTokensPerSecond})
		}
	}
	s.mu.Unlock()
	if err != nil {
		for id := range byID {
			models = append(models, runningPerfModel{ID: id, Name: id})
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var llamaSwapGPUs []metrics.GPU
	metricInfo := s.sup.Info()
	if metricInfo.State == supervisor.Running && metricInfo.URL != "" && companion.Supports(metricInfo.Version, companion.MetricsVersion) {
		if raw, metricErr := swapclient.NewClient(metricInfo.URL, nil).Metrics(ctx); metricErr == nil {
			if parsed, parseErr := metrics.Parse(raw); parseErr == nil {
				llamaSwapGPUs = metrics.ByGPU(parsed)
			}
		}
	}
	seen := map[string]bool{}
	out := PerfView{Now: now, GPUs: physicalGPUs, Samples: samples}
	var wg sync.WaitGroup
	for _, model := range models {
		if seen[model.ID] {
			continue
		}
		seen[model.ID] = true
		rows := byID[model.ID]
		item := PerfModel{ID: model.ID, Name: model.Name, State: model.State, BusySlots: -1, TotalSlots: -1, Series: series(rows, now)}
		item.Live = liveByID[model.ID]
		sort.Slice(item.Live, func(i, j int) bool { return item.Live[i].Slot < item.Live[j].Slot })
		item.LastRequest = lastRequest(rows)
		item.OneMinute = window(rows, item.Live, now, time.Minute)
		item.FifteenMinutes = window(rows, item.Live, now, perfWindowSize)
		out.Models = append(out.Models, item)
	}
	modelGPUs := s.modelGPUMap()
	minuteGPU, minuteSource := s.gpuEnergyWindow(physicalGPUs, now, time.Minute)
	fifteenGPU, fifteenSource := s.gpuEnergyWindow(physicalGPUs, now, perfWindowSize)
	set := Settings{}
	if s.settings != nil {
		set = s.settings.get()
	}
	var totalGenerated int
	for _, item := range out.Models {
		totalGenerated += item.FifteenMinutes.GeneratedTokens
	}
	out.Energy = energyView(sumGPUEnergy(fifteenGPU), fifteenSource, totalGenerated, set)
	var minuteGenerated int
	for _, item := range out.Models {
		minuteGenerated += item.OneMinute.GeneratedTokens
	}
	out.OneMinuteEnergy = energyView(sumGPUEnergy(minuteGPU), minuteSource, minuteGenerated, set)
	for i := range out.Models {
		out.Models[i].OneMinuteEnergy = attributedEnergy(out.Models, i, modelGPUs, minuteGPU, minuteSource, true, set)
		out.Models[i].FifteenMinutesEnergy = attributedEnergy(out.Models, i, modelGPUs, fifteenGPU, fifteenSource, false, set)
	}
	out.LlamaSwapGPUs = llamaSwapGPUs
	// Ask each ready model for its slots at once, so one slow model doesn't
	// add its wait to everyone else's. Each goroutine writes only its own item.
	for i := range out.Models {
		proxy, state := "", ""
		for _, model := range models {
			if model.ID == out.Models[i].ID {
				proxy, state = model.Proxy, model.State
				break
			}
		}
		if proxy == "" || state != "ready" {
			continue
		}
		wg.Add(1)
		go func(item *PerfModel, proxy string) {
			defer wg.Done()
			item.BusySlots, item.TotalSlots, item.SlotsKnown = slotsInfo(ctx, proxy)
		}(&out.Models[i], proxy)
	}
	wg.Wait()
	if err != nil {
		out.Error = err.Error()
	}
	sort.Slice(out.Models, func(i, j int) bool { return out.Models[i].ID < out.Models[j].ID })
	return out
}

func (s *PerfService) sampleGPUData() ([]gpu.GPU, []gpu.Sample) {
	if s.gpus == nil {
		return nil, nil
	}
	gpus, _ := s.gpus.List()
	samples, err := s.gpus.Sample()
	if err != nil {
		return gpus, nil
	}
	return gpus, samples
}

func (s *PerfService) captureEnergy(gpus []gpu.GPU, samples []gpu.Sample, at time.Time) {
	if len(gpus) == 0 {
		return
	}
	counters := make(map[string]uint64, len(gpus))
	known := make(map[string]bool, len(gpus))
	if s.power != nil {
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, physical := range gpus {
			physical := physical
			wg.Add(1)
			go func() {
				defer wg.Done()
				value, err := s.power.Energy(gpu.IdentityOf(physical))
				if err == nil {
					mu.Lock()
					key := gpu.IdentityKey(gpu.IdentityOf(physical))
					counters[key], known[key] = value, true
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.energy == nil {
		s.energy = map[string][]energy.Sample{}
	}
	for _, physical := range gpus {
		key := gpu.IdentityKey(gpu.IdentityOf(physical))
		rows := s.energy[key]
		for _, sample := range samples {
			if !sampleMatchesGPU(physical, sample) {
				continue
			}
			// History repeats on every refresh; only take points newer than
			// what is already stored so the series stays sorted and bounded.
			for _, point := range sample.History {
				if n := len(rows); n > 0 && !point.At.After(rows[n-1].At) {
					continue
				}
				rows = appendEnergyPoint(rows, energy.Sample{At: point.At, PowerW: point.PowerW, PowerAvailable: point.PowerAvailable})
			}
			rows = appendEnergyPoint(rows, energy.Sample{At: at, PowerW: sample.PowerW, PowerAvailable: sample.PowerAvailable})
		}
		if known[key] {
			rows = appendEnergyPoint(rows, energy.Sample{At: at, EnergyMilliJoules: counters[key], EnergyCounterKnown: true})
		}
		cut := at.Add(-perfWindowSize)
		first := 0
		for first < len(rows) && rows[first].At.Before(cut) {
			first++
		}
		s.energy[key] = rows[first:]
	}
}

func appendEnergyPoint(rows []energy.Sample, point energy.Sample) []energy.Sample {
	if !point.At.IsZero() && len(rows) > 0 && rows[len(rows)-1].At.Equal(point.At) {
		last := rows[len(rows)-1]
		if point.PowerAvailable {
			last.PowerW, last.PowerAvailable = point.PowerW, true
		}
		if point.EnergyCounterKnown {
			last.EnergyMilliJoules, last.EnergyCounterKnown = point.EnergyMilliJoules, true
		}
		rows[len(rows)-1] = last
		return rows
	}
	return append(rows, point)
}

func sampleMatchesGPU(physical gpu.GPU, sample gpu.Sample) bool {
	if physical.LUID != "" && sample.LUID != "" && strings.EqualFold(physical.LUID, sample.LUID) {
		return true
	}
	if physical.PCIBus > 0 && sample.PCIBus > 0 {
		return physical.PCIBus == sample.PCIBus && (sample.Name == "" || sameGPUName(physical.Name, sample.Name))
	}
	return sample.Name != "" && sameGPUName(physical.Name, sample.Name)
}

func sameGPUName(a, b string) bool {
	return normalizeGPUName(a) == normalizeGPUName(b)
}

// normalizeGPUName drops trademark marks and vendor words as whole words, so
// "NVIDIA GeForce RTX 4070" matches "GeForce RTX 4070" without cutting model
// names apart.
func normalizeGPUName(name string) string {
	name = strings.ToLower(name)
	for _, token := range []string{"(tm)", "(r)", "®", "™", ","} {
		name = strings.ReplaceAll(name, token, " ")
	}
	var out []string
	for _, word := range strings.Fields(name) {
		switch word {
		case "amd", "nvidia", "intel", "graphics":
			continue
		}
		out = append(out, word)
	}
	return strings.Join(out, " ")
}

type gpuEnergyReading struct {
	Joules    float64
	Available bool
}

func (s *PerfService) gpuEnergyWindow(gpus []gpu.GPU, now time.Time, duration time.Duration) (map[int]gpuEnergyReading, string) {
	start := now.Add(-duration)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int]gpuEnergyReading, len(gpus))
	sources := map[string]bool{}
	for _, physical := range gpus {
		key := gpu.IdentityKey(gpu.IdentityOf(physical))
		rows := append([]energy.Sample(nil), s.energy[key]...)
		joules, ok := energy.CounterEnergyJoules(rows, start, now, 0)
		source := "measured GPU energy counter"
		if !ok {
			joules = energy.IntegratePower(rows, start, now)
			source = "integrated GPU power samples"
			ok = joules > 0
		}
		if ok {
			sources[source] = true
		}
		out[physical.Index] = gpuEnergyReading{Joules: joules, Available: ok}
	}
	return out, energySource(sources)
}

func energySource(sources map[string]bool) string {
	if len(sources) == 0 {
		return ""
	}
	if len(sources) == 1 {
		for source := range sources {
			return source
		}
	}
	return "measured GPU energy counters and integrated GPU power samples"
}

func sumGPUEnergy(readings ...map[int]gpuEnergyReading) float64 {
	var total float64
	for _, rows := range readings {
		for _, row := range rows {
			total += row.Joules
		}
	}
	return total
}

func (s *PerfService) modelGPUMap() map[string][]int {
	if s.lanes == nil {
		return nil
	}
	view := s.lanes.Get()
	out := map[string][]int{}
	for _, lane := range view.Lanes {
		for _, model := range lane.Models {
			out[model.ID] = appendUniqueInt(out[model.ID], lane.GPU.Index)
		}
	}
	for _, model := range view.Split {
		out[model.ID] = append([]int(nil), model.GPUs...)
	}
	return out
}

func appendUniqueInt(values []int, value int) []int {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func energyView(joules float64, source string, generated int, set Settings) PerfEnergy {
	price := set.ElectricityPricePerKWh
	return PerfEnergy{EnergyJoules: joules, EnergyKWh: energy.JoulesToKWh(joules), EnergyAvailable: source != "", Currency: set.ElectricityCurrency,
		EnergySource: source, GeneratedTokens: generated, AverageTokensPerWatt: energy.TokensPerWatt(generated, joules),
		Cost: energy.Cost(joules, price), CostPerMillionGeneratedTokens: energy.CostPerMillionTokens(joules, price, generated)}
}

func attributedEnergy(models []PerfModel, selected int, modelGPUs map[string][]int, readings map[int]gpuEnergyReading, source string, minute bool, set Settings) PerfEnergy {
	item := models[selected]
	tokens := item.OneMinute.GeneratedTokens
	if !minute {
		tokens = item.FifteenMinutes.GeneratedTokens
	}
	if tokens <= 0 {
		return energyView(0, "", 0, set)
	}
	var joules float64
	available := false
	for index, reading := range readings {
		if !reading.Available {
			continue
		}
		users, total := 0, 0
		for _, candidate := range models {
			candidateTokens := candidate.OneMinute.GeneratedTokens
			if !minute {
				candidateTokens = candidate.FifteenMinutes.GeneratedTokens
			}
			if candidateTokens > 0 && containsInt(modelGPUs[candidate.ID], index) {
				users++
				total += candidateTokens
			}
		}
		if users > 0 && containsInt(modelGPUs[item.ID], index) {
			joules += reading.Joules * float64(tokens) / float64(total)
			available = true
		}
	}
	if !available {
		return energyView(0, "", tokens, set)
	}
	return energyView(joules, source, tokens, set)
}

func containsInt(values []int, want int) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

type runningPerfModel struct {
	ID    string `json:"model"`
	Name  string `json:"name"`
	State string `json:"state"`
	Proxy string `json:"proxy"`
}

func (s *PerfService) running() ([]runningPerfModel, error) {
	info := s.sup.Info()
	if info.State != supervisor.Running {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL+"/running", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &httpError{status: resp.Status}
	}
	var body struct {
		Running []runningPerfModel `json:"running"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Running, nil
}

type httpError struct{ status string }

func (e *httpError) Error() string { return "llama-swap /running: " + e.status }

func slicesDeleteBefore(rows []perf.Record, cut time.Time) []perf.Record {
	first := 0
	for first < len(rows) && rows[first].ArrivedAt.Before(cut) {
		first++
	}
	clear(rows[:first]) // don't keep dropped records' strings alive
	return rows[first:]
}

func rate(tokens int, milliseconds float64) float64 {
	if tokens <= 0 || milliseconds <= 0 {
		return 0
	}
	return float64(tokens) * 1000 / milliseconds
}

func requestView(r perf.Record) PerfRequest {
	return PerfRequest{
		Slot: r.Slot, Task: r.Task, PromptTokens: r.PromptTokens, PromptMS: r.PromptMS,
		PromptTokensPerSecond: rate(r.PromptTokens, r.PromptMS), GeneratedTokens: r.GeneratedTokens,
		GenerationMS: r.GenerationMS, GenerationTokensPerSecond: rate(r.GeneratedTokens, r.GenerationMS),
		PromptProcessingMS: r.PromptMS, ArrivedAt: r.ArrivedAt,
	}
}

func lastRequest(rows []perf.Record) *PerfRequest {
	if len(rows) == 0 {
		return nil
	}
	last := rows[0]
	for _, r := range rows[1:] {
		if r.ArrivedAt.After(last.ArrivedAt) {
			last = r
		}
	}
	out := requestView(last)
	return &out
}

// window summarises finished requests in the period plus the ones still
// generating, so a long request shows up before it ends.
func window(rows []perf.Record, live []PerfLive, now time.Time, duration time.Duration) PerfWindow {
	cut := now.Add(-duration)
	var prompt, generation, processing []float64
	count, promptTokens, generatedTokens := 0, 0, 0
	for _, r := range rows {
		if r.ArrivedAt.Before(cut) || r.ArrivedAt.After(now) {
			continue
		}
		count++
		promptTokens += maxInt(r.PromptTokens, 0)
		generatedTokens += maxInt(r.GeneratedTokens, 0)
		if v := rate(r.PromptTokens, r.PromptMS); v > 0 {
			prompt = append(prompt, v)
		}
		if v := rate(r.GeneratedTokens, r.GenerationMS); v > 0 {
			generation = append(generation, v)
		}
		if r.PromptMS > 0 {
			processing = append(processing, r.PromptMS)
		}
	}
	// Live entries are at most perfLiveMaxAge old, so always inside the window.
	for _, l := range live {
		count++
		if l.AverageTokensPerSecond > 0 {
			generation = append(generation, l.AverageTokensPerSecond)
		}
	}
	sort.Float64s(prompt)
	sort.Float64s(generation)
	sort.Float64s(processing)
	return PerfWindow{
		Requests: count, PromptTokens: promptTokens, GeneratedTokens: generatedTokens, RequestsPerMinute: float64(count) / duration.Minutes(),
		PromptAverageTokensPerSecond: average(prompt), PromptP50TokensPerSecond: percentile(prompt, .50), PromptP95TokensPerSecond: percentile(prompt, .95),
		GenerationAverageTokensPerSecond: average(generation), GenerationP50TokensPerSecond: percentile(generation, .50), GenerationP95TokensPerSecond: percentile(generation, .95),
		PromptProcessingAverageMS: average(processing),
		Running:                   len(live),
	}
}

func maxInt(value, floor int) int {
	if value < floor {
		return floor
	}
	return value
}

func average(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var total float64
	for _, v := range values {
		total += v
	}
	return total / float64(len(values))
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	index := int(float64(len(values))*p+.999999) - 1
	if index < 0 {
		index = 0
	}
	return values[index]
}

func series(rows []perf.Record, now time.Time) []PerfPoint {
	cut := now.Add(-perfWindowSize)
	out := make([]PerfPoint, 0, len(rows))
	for _, r := range rows {
		if r.ArrivedAt.Before(cut) || r.ArrivedAt.After(now) {
			continue
		}
		out = append(out, PerfPoint{At: r.ArrivedAt, PromptTokensPerSecond: rate(r.PromptTokens, r.PromptMS), GenerationTokensPerSecond: rate(r.GeneratedTokens, r.GenerationMS)})
	}
	return out
}
