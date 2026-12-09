package hostmem

import (
	"encoding/binary"
	"fmt"
)

// SYSTEM_PROCESS_INFORMATION has the same 64-bit layout on Windows amd64 and
// arm64. The fields used here are fixed before the variable-length image name:
// HardFaultCount is at 16 and UniqueProcessId is at 80. ReadTransferCount is
// intentionally not read here; GetProcessIoCounters is the documented source
// for that per-process counter.
const (
	systemProcessInfoHardFaultOffset = 16
	systemProcessInfoPIDOffset       = 80
)

func parseSystemProcessInformation(buf []byte) (map[int]uint64, error) {
	const pointerSize = 8 // amd64 and arm64, the supported Windows targets
	if ^uint(0)>>32 == 0 {
		return nil, ErrUnsupported // the offsets above are for 64-bit Windows only
	}
	if len(buf) == 0 {
		return nil, fmt.Errorf("empty SYSTEM_PROCESS_INFORMATION buffer")
	}
	out := map[int]uint64{}
	for offset := 0; ; {
		if len(buf)-offset < systemProcessInfoPIDOffset+pointerSize {
			return nil, fmt.Errorf("truncated SYSTEM_PROCESS_INFORMATION entry at %d", offset)
		}
		next := binary.LittleEndian.Uint32(buf[offset:])
		pid64 := binary.LittleEndian.Uint64(buf[offset+systemProcessInfoPIDOffset:])
		if pid64 <= uint64(^uint(0)>>1) && pid64 != 0 {
			out[int(pid64)] = uint64(binary.LittleEndian.Uint32(buf[offset+systemProcessInfoHardFaultOffset:]))
		}
		if next == 0 {
			return out, nil
		}
		if next < systemProcessInfoPIDOffset+pointerSize || uint64(offset)+uint64(next) > uint64(len(buf)) {
			return nil, fmt.Errorf("invalid SYSTEM_PROCESS_INFORMATION next offset %d at %d", next, offset)
		}
		offset += int(next)
	}
}
