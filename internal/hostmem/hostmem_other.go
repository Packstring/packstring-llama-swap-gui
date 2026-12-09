//go:build !windows

package hostmem

// Windows is a stub so the pure decision code and the rest of the app remain
// buildable on Linux and macOS.

func (Windows) Commit() (CommitStats, error) { return CommitStats{}, ErrUnsupported }

func (Windows) Process(int) (ProcessMemory, error) { return ProcessMemory{}, ErrUnsupported }

func (Windows) SampleIO([]int) (map[int]ProcessIO, error) { return nil, ErrUnsupported }

func (Windows) Close() error { return nil }
