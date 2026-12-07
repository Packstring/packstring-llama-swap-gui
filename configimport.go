package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/packstring/packstring/internal/configstore"
	"github.com/packstring/packstring/internal/devices"
	flagcatalogue "github.com/packstring/packstring/internal/flags"
	"github.com/packstring/packstring/internal/gpu"
	cmdlanes "github.com/packstring/packstring/internal/lanes"
	"github.com/packstring/packstring/internal/library"
)

// ConfigImport is a reviewed import. SourcePath is informational; Packstring
// only reads it and always writes the configured Packstring config path.
type ConfigImport struct {
	SourcePath string                    `json:"sourcePath"`
	Summary    configstore.ImportSummary `json:"summary"`
	Problems   []configstore.Problem     `json:"problems"`
	Preview    ConfigPreview             `json:"preview"`
}

// ImportConfig opens a hand-written YAML file and returns its exact text as a
// normal config preview. The selected file is never moved or written.
func (c *ConfigService) ImportConfig() (ConfigImport, error) {
	p, err := application.Get().Dialog.OpenFile().
		SetTitle("Import a llama-swap config.yaml").CanChooseDirectories(false).CanChooseFiles(true).
		PromptForSingleSelection()
	if err != nil || p == "" {
		return ConfigImport{}, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ConfigImport{}, fmt.Errorf("read selected config: %w", err)
	}
	src := string(b)
	summary, err := configstore.AnalyzeImport(src)
	if err != nil {
		return ConfigImport{}, fmt.Errorf("parse selected config: %w", err)
	}
	current, err := c.Load()
	if err != nil {
		return ConfigImport{}, err
	}
	problems := configstore.Validate(b)
	return ConfigImport{
		SourcePath: p,
		Summary:    decorateImport(summary, src, c.lanes, c.adoptedModels()),
		Problems:   problems,
		Preview: ConfigPreview{Current: current.Doc.Text, Text: src, BaseHash: current.Doc.Hash,
			Notes: []string{"The selected file is copied into Packstring's configured config path; the original stays untouched."}},
	}, nil
}

// adoptedModels is nil-safe: a ConfigService without a supervisor or
// settings treats no model as adopted.
func (c *ConfigService) adoptedModels() map[string]bool {
	if c == nil || c.sup == nil {
		return nil
	}
	return c.sup.settings.get().AdoptedModels
}

// ConfigReports returns the same report used by import, for the Models page.
// It reads the active file and never writes it.
func (m *ModelsService) ConfigReports() ([]configstore.ImportModel, error) {
	d, err := m.loadConfig()
	if err != nil {
		return nil, err
	}
	summary, err := configstore.AnalyzeImport(d.Text)
	if err != nil {
		return nil, err
	}
	var adopted map[string]bool
	if m.st != nil {
		if err := m.seedAdopted(d.Text); err != nil {
			return nil, err
		}
		adopted = m.st.get().AdoptedModels
	}
	return decorateImport(summary, d.Text, m.lanes, adopted).Models, nil
}

// AdoptModel only changes Packstring's local form permission. It does not
// rewrite the model command; a later form save uses span-preserving rewriters.
func (m *ModelsService) AdoptModel(id string) error {
	if m.st == nil {
		return errors.New("Packstring settings are unavailable")
	}
	reports, err := m.ConfigReports()
	if err != nil {
		return err
	}
	for _, report := range reports {
		if report.ID != id {
			continue
		}
		if !report.Editable {
			return errors.New(report.RawOnlyReason)
		}
		if err := m.markModelAdopted(id); err != nil {
			return err
		}
		// Capture the current physical adapter identities at adoption time. A
		// later Vulkan reorder can then be reported instead of guessed by index.
		if m.lanes != nil {
			if d, loadErr := m.loadConfig(); loadErr == nil {
				m.rememberModelFromConfig(id, d.Text)
			}
		}
		return nil
	}
	return fmt.Errorf("%s isn't in config.yaml", id)
}

// seedAdopted runs once, the first time this feature sees settings: every
// model already in config.yaml was usable in forms before, so it stays that
// way. Only models brought in by a later import start out unadopted.
func (m *ModelsService) seedAdopted(text string) error {
	if m.st == nil || m.st.get().AdoptedModels != nil {
		return nil
	}
	models, err := configstore.Models(text)
	if err != nil {
		return err
	}
	_, err = m.st.update(func(set *Settings) {
		if set.AdoptedModels != nil {
			return
		}
		set.AdoptedModels = map[string]bool{}
		for _, model := range models {
			set.AdoptedModels[model.ID] = true
		}
	})
	return err
}

func (m *ModelsService) markModelAdopted(id string) error {
	if m.st == nil {
		return errors.New("Packstring settings are unavailable")
	}
	if d, err := m.loadConfig(); err == nil {
		if err := m.seedAdopted(d.Text); err != nil {
			return err
		}
	}
	_, err := m.st.update(func(set *Settings) {
		if set.AdoptedModels == nil {
			set.AdoptedModels = map[string]bool{}
		}
		set.AdoptedModels[id] = true
	})
	return err
}

func (m *ModelsService) forgetModelAdopted(id string) error {
	if m.st == nil {
		return nil
	}
	_, err := m.st.update(func(set *Settings) {
		delete(set.AdoptedModels, id)
	})
	return err
}

func decorateImport(summary configstore.ImportSummary, src string, service *LanesService, adopted map[string]bool) configstore.ImportSummary {
	global := configstore.GlobalMacros(src)
	var gpus []gpu.GPU
	deviceCache := map[string][]devices.Mapped{}
	if service != nil {
		gpus = service.gpuInfo()
	}
	ports := map[string][]string{}
	for i := range summary.Models {
		m := &summary.Models[i]
		expanded := cmdlanes.Expand(m.Cmd, m.ID, modelMacros(src, m.ID), global)
		c := cmdlanes.Parse(expanded)
		m.ExpandedCmd, m.ModelPath, m.Devices, m.Port = expanded, c.Model, c.Devices, c.Port
		m.FromConfig = true
		m.Adopted = adopted[m.ID]
		switch {
		case !c.LlamaServer:
			m.RawOnlyReason = "the command is not a direct llama-server command (it may be a shell wrapper or another upstream)"
		case strings.Contains(c.Binary, "${"):
			m.RawOnlyReason = "the llama-server executable still contains an unknown macro"
		case c.Model == "":
			m.RawOnlyReason = "Packstring could not find a model path (-m or --model)"
		case strings.Contains(c.Model, "${"):
			m.RawOnlyReason = "the model path still contains an unknown macro"
		case !looksLikeModelPath(c.Model):
			m.RawOnlyReason = "the model path is not a GGUF file path Packstring can inspect"
		case len(c.Devices) == 0:
			m.RawOnlyReason = "the command has no explicit --device, so its GPU placement is not safe to edit"
		default:
			m.Editable = true
		}
		if m.ModelPath != "" && !strings.Contains(m.ModelPath, "${") {
			if _, err := os.Stat(m.ModelPath); err != nil {
				m.MissingModel = true
				m.Warnings = append(m.Warnings, "model file was not found at the configured path (measured from this machine)")
			}
		}
		if service != nil && c.LlamaServer && len(c.Devices) > 0 && c.Binary != "" {
			env := library.ExpandEnv(modelEnv(src, m.ID))
			cacheKey := c.Binary + "\x00" + strings.Join(env, "\x00")
			mapped, cached := deviceCache[cacheKey]
			if !cached {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				ds, err := service.listDevices(ctx, c.Binary, env)
				cancel()
				if err != nil {
					m.Warnings = appendUnique(m.Warnings, "couldn't list llama.cpp devices: "+err.Error())
					m.DeviceMismatch = true
				} else {
					mapped = devices.Match(gpus, ds)
					deviceCache[cacheKey] = mapped
				}
			}
			byName := map[string]devices.Mapped{}
			for _, d := range mapped {
				byName[d.Name] = d
			}
			for _, name := range c.Devices {
				d, ok := byName[name]
				if !ok || d.GPU < 0 {
					m.Warnings = appendUnique(m.Warnings, name+" did not match a GPU on this machine")
					m.DeviceMismatch = true
					continue
				}
				if !slices.Contains(m.GPUs, d.GPU) {
					m.GPUs = append(m.GPUs, d.GPU)
				}
				if !d.Sure {
					m.Warnings = appendUnique(m.Warnings, name+" matched by name and VRAM, but the adapter match is not certain")
				}
				for _, g := range gpus {
					if g.Index == d.GPU && !slices.Contains(m.GPUNames, g.Name) {
						m.GPUNames = append(m.GPUNames, g.Name)
					}
				}
			}
			var remembered map[string]gpu.Identity
			if service.settings != nil {
				remembered = service.settings.get().DeviceIdentities[m.ID]
			}
			for _, mismatch := range devices.Compare(gpus, mapped, remembered) {
				m.Warnings = appendUnique(m.Warnings, mismatch.Device+" now maps to "+mismatch.Current.Name+" instead of "+mismatch.Expected.Name)
				m.DeviceMismatch = true
			}
		}
		if service != nil && c.LlamaServer && c.Binary != "" {
			if cat, err := service.flags.List(context.Background(), c.Binary, library.ExpandEnv(modelEnv(src, m.ID))); err == nil && len(cat) > 0 {
				m.UnknownFlags = flagcatalogue.Unknown(cmdlanes.Split(expanded), cat)
				if len(m.UnknownFlags) > 0 {
					m.Warnings = append(m.Warnings, "unknown flags in the measured llama-server build: "+strings.Join(m.UnknownFlags, ", "))
					if m.Editable {
						m.Editable = false
						m.RawOnlyReason = "the selected llama-server build does not recognise: " + strings.Join(m.UnknownFlags, ", ")
					}
				}
			}
		}
		if m.Port != "" && !strings.Contains(m.Port, "${") {
			ports[m.Port] = append(ports[m.Port], m.ID)
		}
		if m.RawOnlyReason != "" && !m.Adopted {
			m.Warnings = appendUnique(m.Warnings, "raw-only: "+m.RawOnlyReason)
		}
	}
	for port, ids := range ports {
		if len(ids) < 2 {
			continue
		}
		for _, id := range ids {
			for i := range summary.Models {
				if summary.Models[i].ID == id {
					summary.Models[i].Warnings = appendUnique(summary.Models[i].Warnings, "port "+port+" is also used by "+strings.Join(ids, ", ")+" (measured from the commands)")
				}
			}
		}
	}
	return summary
}

func modelMacros(src, id string) map[string]string {
	models, err := configstore.Models(src)
	if err != nil {
		return nil
	}
	for _, model := range models {
		if model.ID == id {
			return model.Macros
		}
	}
	return nil
}

func modelEnv(src, id string) []string {
	models, err := configstore.Models(src)
	if err != nil {
		return nil
	}
	for _, model := range models {
		if model.ID == id {
			return model.Env
		}
	}
	return nil
}

func looksLikeModelPath(path string) bool {
	low := strings.ToLower(filepath.Ext(strings.ReplaceAll(path, `\`, "/")))
	return low == ".gguf"
}

func appendUnique(values []string, value string) []string {
	if slices.Contains(values, value) {
		return values
	}
	return append(values, value)
}
