// Package membreak extracts the memory buffers llama-server reports while it
// loads a model. It is deliberately independent of devices and Windows APIs.
package membreak

import (
	"bufio"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Device is the load-time memory reported for one llama.cpp device. Device
// names are kept as printed because their number is only meaningful to that
// llama-server build and session.
type Device struct {
	Name       string `json:"name"`
	WeightsMiB int    `json:"weightsMiB,omitempty"`
	KVMiB      int    `json:"kvMiB,omitempty"`
	ComputeMiB int    `json:"computeMiB,omitempty"`
	DraftMiB   int    `json:"draftMiB,omitempty"`
	VisionMiB  int    `json:"visionMiB,omitempty"`
	OtherMiB   int    `json:"otherMiB,omitempty"`
}

// TotalMiB returns all recognised buffers on a device.
func (d Device) TotalMiB() int {
	return d.WeightsMiB + d.KVMiB + d.ComputeMiB + d.DraftMiB + d.VisionMiB + d.OtherMiB
}

// IsHost reports whether llama.cpp printed a CPU or host-side buffer.
func (d Device) IsHost() bool {
	name := strings.ToUpper(strings.TrimSpace(d.Name))
	return name == "CPU" || strings.HasPrefix(name, "CPU_") || strings.HasSuffix(name, "_HOST")
}

// Breakdown is the partial result from one model load. Missing lines are not
// errors; callers can show whatever the build reported.
type Breakdown struct {
	Devices  []Device `json:"devices,omitempty"`
	HostMiB  int      `json:"hostMiB,omitempty"`
	TotalMiB int      `json:"totalMiB,omitempty"`
}

// Parser holds only the small amount of section state needed because a draft
// model's buffer lines repeat the main model's llama.cpp format.
type Parser struct {
	devices map[string]*Device
	order   []string
	section section
	main    string
	seen    bool
}

type section uint8

const (
	sectionMain section = iota
	sectionDraft
	sectionVision
)

var (
	// The device token is intentionally broad: current builds use CUDA0,
	// ROCm0, Vulkan0, SYCL0, CPU and names ending in _Host.
	bufferRE = regexp.MustCompile(`(?i)\b([A-Za-z][A-Za-z0-9_-]*)\s+(model|kv|compute|output)\s+buffer\s+size\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*(MiB|MB|GiB|GB)\b`)
	// Some CLIP builds omit the buffer kind between the device and size.
	clipLooseRE = regexp.MustCompile(`(?i)\b([A-Za-z][A-Za-z0-9_-]*)\s+buffer\s+size\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*(MiB|MB|GiB|GB)\b`)
	modelPathRE = regexp.MustCompile(`(?i)(?:loading|load(?:ing)?|model)\s+(?:model\s+)?(?:from\s+)?['"]?([^'"]+\.(?:gguf|safetensors))`)
)

// New returns an empty parser for one load attempt.
func New() *Parser {
	return &Parser{devices: map[string]*Device{}}
}

// Parse parses a complete load log. It never returns an error: llama.cpp log
// wording varies, and an unrecognised line is simply not part of the result.
func Parse(text string) Breakdown {
	p := New()
	sc := bufio.NewScanner(strings.NewReader(text))
	// -lv 4 logs can carry long prompt or JSON lines; don't stop at 64 KiB.
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		p.Consume(sc.Text())
	}
	return p.Breakdown()
}

// Consume adds one line to the current load.
func (p *Parser) Consume(line string) {
	if p == nil {
		return
	}
	lower := strings.ToLower(line)
	// Current multimodal builds use mtmd_ prefixes instead of the older
	// clip_ names. Keep both forms because installed builds can be mixed.
	vision := strings.Contains(lower, "mtmd_") || strings.Contains(lower, "clip_model_loader") || strings.Contains(lower, "clip_ctx") ||
		strings.Contains(lower, "mmproj") || strings.Contains(lower, "projector")
	if m := modelPathRE.FindStringSubmatch(line); m != nil {
		path := strings.TrimRight(m[1], "'\"")
		if vision || strings.Contains(strings.ToLower(path), "mmproj") {
			p.section = sectionVision
		} else if !p.seen {
			p.main, p.seen, p.section = path, true, sectionMain
		} else if strings.Contains(lower, "draft") || strings.Contains(lower, "speculative") || path != p.main {
			p.section = sectionDraft
		}
	}
	if m := bufferRE.FindStringSubmatch(line); m != nil {
		p.add(m[1], strings.ToLower(m[2]), parseMiB(m[3], m[4]), vision)
		return
	}
	if vision {
		if m := clipLooseRE.FindStringSubmatch(line); m != nil {
			p.add(m[1], "vision", parseMiB(m[2], m[3]), true)
		}
	}
}

func (p *Parser) add(name, kind string, value int, clip bool) {
	if value <= 0 || name == "" {
		return
	}
	d := p.devices[name]
	if d == nil {
		d = &Device{Name: name}
		p.devices[name] = d
		p.order = append(p.order, name)
	}
	if clip || p.section == sectionVision {
		d.VisionMiB += value
		return
	}
	if p.section == sectionDraft {
		d.DraftMiB += value
		return
	}
	switch kind {
	case "model":
		d.WeightsMiB += value
	case "kv":
		d.KVMiB += value
	case "compute":
		d.ComputeMiB += value
	case "output":
		d.OtherMiB += value
	case "vision":
		d.VisionMiB += value
	default:
		d.OtherMiB += value
	}
}

// Breakdown returns a stable, copied snapshot safe to expose to a service.
func (p *Parser) Breakdown() Breakdown {
	if p == nil {
		return Breakdown{}
	}
	out := Breakdown{Devices: make([]Device, 0, len(p.order))}
	for _, name := range p.order {
		d := *p.devices[name]
		out.Devices = append(out.Devices, d)
		out.TotalMiB += d.TotalMiB()
		if d.IsHost() {
			out.HostMiB += d.TotalMiB()
		}
	}
	return out
}

func parseMiB(raw, unit string) int {
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || n <= 0 {
		return 0
	}
	if strings.EqualFold(unit, "gib") || strings.EqualFold(unit, "gb") {
		n *= 1024
	}
	return int(math.Round(n))
}
