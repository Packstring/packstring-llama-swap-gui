//go:build windows

package hostmem

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	psapi                    = syscall.NewLazyDLL("psapi.dll")
	procGetPerformanceInfo   = psapi.NewProc("GetPerformanceInfo")
	procGetProcessMemoryInfo = psapi.NewProc("GetProcessMemoryInfo")
	procGetProcessIoCounters = syscall.NewLazyDLL("kernel32.dll").NewProc("GetProcessIoCounters")
	pdh                      = syscall.NewLazyDLL("pdh.dll")
	procPdhOpenQuery         = pdh.NewProc("PdhOpenQueryW")
	procPdhAddEnglishCounter = pdh.NewProc("PdhAddEnglishCounterW")
	procPdhCollectQueryData  = pdh.NewProc("PdhCollectQueryData")
	procPdhGetFormattedArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
	procPdhGetFormattedValue = pdh.NewProc("PdhGetFormattedCounterValue")
	procPdhCloseQuery        = pdh.NewProc("PdhCloseQuery")
	ntdll                    = syscall.NewLazyDLL("ntdll.dll")
	procNtQuerySystemInfo    = ntdll.NewProc("NtQuerySystemInformation")
)

const (
	pdhFmtLarge                = 0x00000400
	pdhMoreData                = 0x800007D2
	pdhNoInstance              = 0x800007D1
	ntStatusInfoLengthMismatch = 0xC0000004
	systemProcessInformation   = 5
)

// performanceInfo mirrors PERFORMANCE_INFORMATION. Every count after cb is a
// SIZE_T (uintptr on 64-bit Windows), and PageSize comes after KernelNonpaged.
type performanceInfo struct {
	Size              uint32
	CommitTotal       uintptr
	CommitLimit       uintptr
	CommitPeak        uintptr
	PhysicalTotal     uintptr
	PhysicalAvailable uintptr
	SystemCache       uintptr
	KernelTotal       uintptr
	KernelPaged       uintptr
	KernelNonpaged    uintptr
	PageSize          uintptr
	HandleCount       uint32
	ProcessCount      uint32
	ThreadCount       uint32
}

type processMemoryCountersEx struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

type pdhCounter struct {
	query   uintptr
	counter uintptr
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

var sharedCounter struct {
	sync.Mutex
	counter *pdhCounter
}

var systemFaultCounter struct {
	sync.Mutex
	counter    *pdhCounter
	last       time.Time
	cumulative float64 // kept fractional so low rates over short ticks aren't lost
}

// Commit reads the system-wide Windows commit counters. The values are in
// pages, so multiply by the reported page size here and nowhere else.
func (Windows) Commit() (CommitStats, error) {
	var info performanceInfo
	info.Size = uint32(unsafe.Sizeof(info))
	r, _, err := procGetPerformanceInfo.Call(uintptr(unsafe.Pointer(&info)), uintptr(info.Size))
	if r == 0 {
		return CommitStats{}, fmt.Errorf("GetPerformanceInfo: %w", err)
	}
	page := uint64(info.PageSize)
	return CommitStats{CommitTotalBytes: uint64(info.CommitTotal) * page, CommitLimitBytes: uint64(info.CommitLimit) * page,
		PhysicalTotalBytes: uint64(info.PhysicalTotal) * page}, nil
}

// Process reads PrivateUsage and WorkingSetSize, then the per-adapter shared
// counter. Access is limited to querying the process; no process is changed.
func (Windows) Process(pid int) (ProcessMemory, error) {
	if pid <= 0 {
		return ProcessMemory{}, errors.New("invalid process id")
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(pid))
	if err != nil {
		return ProcessMemory{}, fmt.Errorf("OpenProcess %d: %w", pid, err)
	}
	defer windows.CloseHandle(h)
	counters := processMemoryCountersEx{CB: uint32(unsafe.Sizeof(processMemoryCountersEx{}))}
	r, _, callErr := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&counters)), uintptr(counters.CB))
	if r == 0 {
		return ProcessMemory{}, fmt.Errorf("GetProcessMemoryInfo %d: %w", pid, callErr)
	}
	shared, err := sharedUsage(pid)
	if err != nil && !errors.Is(err, errNoInstances) {
		return ProcessMemory{}, err
	}
	return ProcessMemory{PID: pid, PrivateBytes: uint64(counters.PrivateUsage), WorkingSetBytes: uint64(counters.WorkingSetSize), Shared: shared}, nil
}

// SampleIO gets all requested process read counters and walks the system
// process list once for hard faults. If the NT query is unavailable, the
// documented PDH system counter is integrated and marked system-wide.
func (Windows) SampleIO(pids []int) (map[int]ProcessIO, error) {
	requested := map[int]bool{}
	for _, pid := range pids {
		if pid > 0 {
			requested[pid] = true
		}
	}
	if len(requested) == 0 {
		return map[int]ProcessIO{}, nil
	}
	hardFaults, err := queryHardFaults()
	systemWide := false
	if err != nil {
		hardFaults, err = systemWideHardFaults()
		if err != nil {
			return nil, fmt.Errorf("hard-fault counters: %w", err)
		}
		systemWide = true
	}
	out := make(map[int]ProcessIO, len(requested))
	for pid := range requested {
		h, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if openErr != nil {
			continue // the server exited between the process snapshot and this tick
		}
		var counters ioCounters
		r, _, callErr := procGetProcessIoCounters.Call(uintptr(h), uintptr(unsafe.Pointer(&counters)))
		windows.CloseHandle(h)
		if r == 0 {
			continue
		}
		row := ProcessIO{PID: pid, At: time.Now(), ReadBytes: counters.ReadTransferCount, HardFaults: hardFaults[pid], HardFaultsSystemWide: systemWide}
		if systemWide {
			row.HardFaults = hardFaults[0]
		}
		out[pid] = row
		_ = callErr
	}
	return out, nil
}

func queryHardFaults() (map[int]uint64, error) {
	bufferSize := uint32(256 * 1024)
	for range 6 {
		buf := make([]byte, bufferSize)
		var returned uint32
		status, _, _ := procNtQuerySystemInfo.Call(systemProcessInformation, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&returned)))
		if uint32(status) == 0 {
			return parseSystemProcessInformation(buf[:returned])
		}
		if uint32(status) != ntStatusInfoLengthMismatch {
			return nil, fmt.Errorf("NtQuerySystemInformation: 0x%08x", uint32(status))
		}
		if returned > bufferSize {
			bufferSize = returned + 64*1024
		} else {
			bufferSize *= 2
		}
	}
	return nil, errors.New("NtQuerySystemInformation buffer did not settle")
}

func systemWideHardFaults() (map[int]uint64, error) {
	systemFaultCounter.Lock()
	defer systemFaultCounter.Unlock()
	if systemFaultCounter.counter == nil {
		counter, err := newCounter(`\Memory\Pages Input/sec`)
		if err != nil {
			return nil, err
		}
		// A rate counter needs two collections before it has a value. Prime it
		// here so the first read below does not fail and recreate the counter.
		procPdhCollectQueryData.Call(counter.query)
		systemFaultCounter.counter = counter
	}
	items, err := systemFaultCounter.counter.readScalar()
	if err != nil {
		systemFaultCounter.counter.close()
		systemFaultCounter.counter = nil
		return nil, err
	}
	now := time.Now()
	if !systemFaultCounter.last.IsZero() {
		seconds := now.Sub(systemFaultCounter.last).Seconds()
		if seconds > 0 && items > 0 {
			systemFaultCounter.cumulative += float64(items) * seconds
		}
	}
	systemFaultCounter.last = now
	return map[int]uint64{0: uint64(systemFaultCounter.cumulative)}, nil
}

// Close releases the long-lived PDH query used for shared-memory samples.
func (Windows) Close() error {
	sharedCounter.Lock()
	if sharedCounter.counter != nil {
		sharedCounter.counter.close()
		sharedCounter.counter = nil
	}
	sharedCounter.Unlock()
	systemFaultCounter.Lock()
	if systemFaultCounter.counter != nil {
		systemFaultCounter.counter.close()
		systemFaultCounter.counter = nil
	}
	systemFaultCounter.last = time.Time{}
	systemFaultCounter.cumulative = 0
	systemFaultCounter.Unlock()
	return nil
}

var errNoInstances = errors.New("no PDH instances")

type counterItem struct {
	name  string
	value int64
}

func sharedUsage(pid int) ([]SharedUsage, error) {
	items, err := readCounter(`\GPU Process Memory(*)\Shared Usage`)
	if err != nil {
		return nil, err
	}
	byLUID := map[string]uint64{}
	for _, item := range items {
		gotPID, luid, ok := parseProcessCounterName(item.name)
		if !ok || gotPID != pid || item.value <= 0 {
			continue
		}
		byLUID[luid] += uint64(item.value)
	}
	out := make([]SharedUsage, 0, len(byLUID))
	for luid, bytes := range byLUID {
		out = append(out, SharedUsage{LUID: luid, SharedBytes: bytes})
	}
	return out, nil
}

func parseProcessCounterName(name string) (int, string, bool) {
	name = strings.ToLower(name)
	rest, ok := strings.CutPrefix(name, "pid_")
	if !ok {
		return 0, "", false
	}
	pidText, luid, ok := strings.Cut(rest, "_")
	if !ok {
		return 0, "", false
	}
	gotPID, err := strconv.Atoi(pidText)
	if err != nil {
		return 0, "", false
	}
	if i := strings.Index(luid, "_phys_"); i > 0 {
		luid = luid[:i]
	}
	return gotPID, luid, strings.HasPrefix(luid, "luid_")
}

func readCounter(path string) ([]counterItem, error) {
	sharedCounter.Lock()
	defer sharedCounter.Unlock()
	if sharedCounter.counter == nil {
		counter, err := newCounter(path)
		if err != nil {
			return nil, err
		}
		sharedCounter.counter = counter
	}
	items, err := sharedCounter.counter.read()
	if err == nil || errors.Is(err, errNoInstances) {
		return items, err
	}
	sharedCounter.counter.close()
	sharedCounter.counter = nil
	return nil, err
}

func newCounter(path string) (*pdhCounter, error) {
	var query, counter uintptr
	if r, _, _ := procPdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&query))); r != 0 {
		return nil, fmt.Errorf("PdhOpenQuery: 0x%08x", r)
	}
	p, _ := syscall.UTF16PtrFromString(path)
	if r, _, _ := procPdhAddEnglishCounter.Call(query, uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&counter))); r != 0 {
		procPdhCloseQuery.Call(query)
		return nil, fmt.Errorf("PdhAddEnglishCounter: 0x%08x", r)
	}
	return &pdhCounter{query: query, counter: counter}, nil
}

func (c *pdhCounter) close() {
	if c != nil && c.query != 0 {
		procPdhCloseQuery.Call(c.query)
		c.query, c.counter = 0, 0
	}
}

func (c *pdhCounter) read() ([]counterItem, error) {
	if r, _, _ := procPdhCollectQueryData.Call(c.query); r != 0 {
		return nil, fmt.Errorf("PdhCollectQueryData: 0x%08x", r)
	}
	type item struct {
		Name    *uint16
		CStatus uint32
		_       uint32
		Value   int64
	}
	var size, count uint32
	// PDH_STATUS is 32 bits; compare it as uint32 so a sign-extended return
	// value still matches the error constants.
	r, _, _ := procPdhGetFormattedArray.Call(c.counter, pdhFmtLarge, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	status := uint32(r)
	if status == pdhNoInstance || size == 0 {
		return nil, errNoInstances
	}
	if status != pdhMoreData {
		return nil, fmt.Errorf("PdhGetFormattedCounterArray (size): 0x%08x", status)
	}
	buf := make([]byte, size)
	r, _, _ = procPdhGetFormattedArray.Call(c.counter, pdhFmtLarge, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])))
	if status = uint32(r); status != 0 {
		return nil, fmt.Errorf("PdhGetFormattedCounterArray: 0x%08x", status)
	}
	items := unsafe.Slice((*item)(unsafe.Pointer(&buf[0])), count)
	out := make([]counterItem, 0, len(items))
	for _, item := range items {
		out = append(out, counterItem{name: utf16String(item.Name), value: item.Value})
	}
	return out, nil
}

func (c *pdhCounter) readScalar() (int64, error) {
	if r, _, _ := procPdhCollectQueryData.Call(c.query); r != 0 {
		return 0, fmt.Errorf("PdhCollectQueryData: 0x%08x", r)
	}
	var value struct {
		CStatus uint32
		Value   int64
	}
	var valueType uint32
	if r, _, _ := procPdhGetFormattedValue.Call(c.counter, pdhFmtLarge, uintptr(unsafe.Pointer(&valueType)), uintptr(unsafe.Pointer(&value))); r != 0 {
		return 0, fmt.Errorf("PdhGetFormattedCounterValue: 0x%08x", r)
	}
	if value.CStatus != 0 {
		return 0, fmt.Errorf("Pdh counter status: 0x%08x", value.CStatus)
	}
	return value.Value, nil
}

func utf16String(p *uint16) string {
	return windows.UTF16PtrToString(p)
}
