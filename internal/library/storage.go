package library

import "strings"

// StorageKind is deliberately small: these are the choices useful when
// deciding where a lazily-read model should live.
type StorageKind string

const (
	StorageNVMeSSD StorageKind = "NVMe SSD"
	StorageSATASSD StorageKind = "SATA SSD"
	StorageHDD     StorageKind = "HDD"
	StorageUSB     StorageKind = "USB"
	StorageNetwork StorageKind = "network"
	StorageUnknown StorageKind = "unknown"
)

// Bus types use the values assigned by STORAGE_BUS_TYPE in the Windows SDK.
// Keeping them here makes classification testable without Windows headers.
const (
	busTypeUSB  uint32 = 7
	busTypeSATA uint32 = 11
	busTypeNVMe uint32 = 17
)

// StorageInfo describes the volume containing a model. Volume is a display
// hint only; the kind and bus are the important parts.
type StorageInfo struct {
	Kind    StorageKind `json:"kind"`
	Bus     string      `json:"bus"`
	Volume  string      `json:"volume,omitempty"`
	Network bool        `json:"network,omitempty"`
}

// ClassifyStorage converts Windows' independent network, seek-penalty and bus
// answers into the small user-facing classification. It is pure so fixtures
// and non-Windows builds do not need a disk.
func ClassifyStorage(network, seekPenaltyKnown, seekPenalty bool, bus uint32) StorageInfo {
	if network {
		return StorageInfo{Kind: StorageNetwork, Bus: "network", Network: true}
	}
	switch bus {
	case busTypeNVMe:
		return StorageInfo{Kind: StorageNVMeSSD, Bus: "NVMe"}
	case busTypeSATA:
		if seekPenaltyKnown && !seekPenalty {
			return StorageInfo{Kind: StorageSATASSD, Bus: "SATA"}
		}
		if seekPenaltyKnown && seekPenalty {
			return StorageInfo{Kind: StorageHDD, Bus: "SATA"}
		}
		return StorageInfo{Kind: StorageUnknown, Bus: "SATA"}
	case busTypeUSB:
		return StorageInfo{Kind: StorageUSB, Bus: "USB"}
	default:
		if seekPenaltyKnown && seekPenalty {
			return StorageInfo{Kind: StorageHDD, Bus: busName(bus)}
		}
		return StorageInfo{Kind: StorageUnknown, Bus: busName(bus)}
	}
}

func busName(bus uint32) string {
	switch bus {
	case 3:
		return "ATA"
	case 10:
		return "SAS"
	case 14:
		return "Virtual"
	case 16:
		return "Spaces"
	default:
		return "unknown"
	}
}

// StorageWarning returns advice only when the command is likely to read the
// model lazily. An absent --lazy-mode is not treated as lazy: the flag's
// default has changed across llama.cpp releases and must not be guessed.
func StorageWarning(info StorageInfo, lazyMode string, cpuMoE int) string {
	mode := strings.ToLower(strings.TrimSpace(lazyMode))
	lazy := mode != "" && mode != "off" && mode != "false" && mode != "0"
	if info.Kind != StorageNetwork && !info.Network && !lazy && cpuMoE <= 0 {
		return ""
	}
	if info.Kind == StorageNetwork || info.Network {
		return "Network storage can make model reads and CPU-expert loads much slower; move the model to a local SSD if possible."
	}
	if info.Kind == StorageNVMeSSD {
		return ""
	}
	reason := "lazy model reads"
	if cpuMoE > 0 {
		reason = "CPU experts"
	}
	if lazy && cpuMoE > 0 {
		reason = "lazy model reads and CPU experts"
	}
	return reason + " can be slow on " + string(info.Kind) + "; try --lazy-mode off or move the model to an NVMe SSD."
}

// SlotSaveAdvice is intentionally not a size estimate. Slot file size varies
// with context, slot settings and llama.cpp version; #14 has not measured it.
func SlotSaveAdvice(path string) string {
	if path == "" {
		return ""
	}
	return "Slot saves write here; size depends on the slot and context. Prefer a drive other than the OS/page-file drive."
}
