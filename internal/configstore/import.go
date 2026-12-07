package configstore

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// ImportSummary describes a hand-written config without changing it. The
// command-specific fields are filled by the app's lanes parser; this package
// owns the YAML-shaped parts so comments and unknown keys stay raw.
type ImportSummary struct {
	Models []ImportModel `json:"models"`
	Macros []string      `json:"macros"`
	Groups []string      `json:"groups"`
	Matrix []string      `json:"matrix"`
	Peers  []string      `json:"peers"`
	Hooks  []string      `json:"hooks"`
}

// ImportModel is the per-model portion of an import report.
type ImportModel struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Line           int      `json:"line"`
	Cmd            string   `json:"cmd"`
	ExpandedCmd    string   `json:"expandedCmd"`
	ModelPath      string   `json:"modelPath"`
	Devices        []string `json:"devices"`
	Port           string   `json:"port"`
	Editable       bool     `json:"editable"`
	RawOnlyReason  string   `json:"rawOnlyReason"`
	Warnings       []string `json:"warnings"`
	MissingModel   bool     `json:"missingModel"`
	DeviceMismatch bool     `json:"deviceMismatch"`
	Adopted        bool     `json:"adopted"`
	FromConfig     bool     `json:"fromConfig"`
	GPUs           []int    `json:"gpus"`
	GPUNames       []string `json:"gpuNames"`
	UnknownFlags   []string `json:"unknownFlags"`
}

// AnalyzeImport reads only the YAML structure needed for the import summary.
// It deliberately does not marshal the document: the original text is the
// value later sent through the normal config preview and save path.
func AnalyzeImport(src string) (ImportSummary, error) {
	root, err := parseRoot(src)
	if err != nil {
		return ImportSummary{}, err
	}
	var out ImportSummary
	for _, field := range []struct {
		name string
		dst  *[]string
	}{
		{"macros", &out.Macros}, {"groups", &out.Groups}, {"matrix", &out.Matrix},
		{"peers", &out.Peers}, {"hooks", &out.Hooks},
	} {
		if n, _ := child(root, field.name); n != nil {
			*field.dst = mappingKeysOrItems(deref(n))
		}
	}
	// llama-swap also accepts groups and matrix under the router settings.
	// Report those forms too; the source remains untouched either way.
	for _, field := range []struct {
		name string
		dst  *[]string
	}{
		{"groups", &out.Groups}, {"matrix", &out.Matrix},
	} {
		if len(*field.dst) != 0 {
			continue
		}
		if _, n := find(root, []string{"routing", "router", "settings", field.name}); n != nil {
			*field.dst = mappingKeysOrItems(deref(n))
		}
	}

	models, _ := child(root, "models")
	models = deref(models)
	if models == nil {
		return out, nil
	}
	if models.Kind != yaml.MappingNode {
		return ImportSummary{}, fmt.Errorf("models must be a mapping")
	}
	for i := 0; i+1 < len(models.Content); i += 2 {
		key, value := models.Content[i], deref(models.Content[i+1])
		var raw rawModel
		if value != nil {
			_ = value.Decode(&raw)
		}
		out.Models = append(out.Models, ImportModel{ID: key.Value, Name: raw.Name, Line: key.Line, Cmd: raw.Cmd})
	}
	return out, nil
}

func mappingKeysOrItems(n *yaml.Node) []string {
	if n == nil {
		return nil
	}
	var out []string
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			out = append(out, n.Content[i].Value)
		}
	case yaml.SequenceNode:
		for _, item := range n.Content {
			if item.Kind == yaml.ScalarNode {
				out = append(out, item.Value)
			} else if item.Kind == yaml.SequenceNode {
				var values []string
				for _, nested := range item.Content {
					if nested.Kind == yaml.ScalarNode {
						values = append(values, nested.Value)
					}
				}
				if len(values) > 0 {
					out = append(out, strings.Join(values, ", "))
				}
			}
		}
	}
	return out
}
