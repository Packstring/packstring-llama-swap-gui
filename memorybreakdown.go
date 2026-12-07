package main

import (
	"fmt"

	"github.com/packstring/packstring/internal/configstore"
	"github.com/packstring/packstring/internal/lanes"
	"github.com/packstring/packstring/internal/logstore"
)

// MemoryBreakdownResult reports a reviewed log-level change.
type MemoryBreakdownResult struct {
	Enabled bool   `json:"enabled"`
	Error   string `json:"error"`
}

// PreviewMemoryBreakdown raises llama-server's load-log verbosity. It changes
// only the command and leaves the actual config write to ConfigDiff/Save.
func (m *ModelsService) PreviewMemoryBreakdown(id string) (ConfigPreview, error) {
	d, err := m.loadConfig()
	if err != nil {
		return ConfigPreview{}, err
	}
	models, err := configstore.Models(d.Text)
	if err != nil {
		return ConfigPreview{}, err
	}
	for _, summary := range models {
		if summary.ID != id {
			continue
		}
		cmd := lanes.Parse(lanes.Expand(summary.Cmd, summary.ID, summary.Macros, configstore.GlobalMacros(d.Text)))
		if !cmd.LlamaServer {
			return ConfigPreview{}, fmt.Errorf("%s isn't a llama-server model", id)
		}
		rewritten, err := lanes.RewriteLogVerbosity(summary.Cmd, 4)
		if err != nil {
			return ConfigPreview{}, fmt.Errorf("couldn't rewrite log verbosity: %w", err)
		}
		text, err := configstore.SetValue(d.Text, []string{"models", id, "cmd"}, rewritten)
		if err != nil {
			return ConfigPreview{}, fmt.Errorf("couldn't update cmd: %w", err)
		}
		return ConfigPreview{Current: d.Text, Text: normalizeConfigText(text), BaseHash: d.Hash, ID: id,
			Notes: []string{"takes effect on the next load and adds about 250 log lines per load"}}, nil
	}
	return ConfigPreview{}, fmt.Errorf("%s isn't in config.yaml", id)
}

// SaveMemoryBreakdown commits a reviewed verbosity preview and restores models
// that were running before llama-swap reloaded config.yaml.
func (m *ModelsService) SaveMemoryBreakdown(id string, p ConfigPreview) MemoryBreakdownResult {
	prev := m.lanes.RunningIDs()
	res, err := m.cfg.save(p.Text, p.BaseHash, false)
	if err != nil {
		return MemoryBreakdownResult{Error: err.Error()}
	}
	if res.Conflict {
		return MemoryBreakdownResult{Error: "config.yaml changed on disk meanwhile; try again"}
	}
	if !res.Saved {
		msg := "llama-swap rejected the change"
		if len(res.Problems) > 0 {
			msg += ": " + res.Problems[0].Message
		}
		return MemoryBreakdownResult{Error: msg}
	}
	logEvent(id, logstore.Info, "Enabled llama-server memory breakdown logging")
	m.lanes.restoreAfterReload(prev, "")
	return MemoryBreakdownResult{Enabled: true}
}
