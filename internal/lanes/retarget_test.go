package lanes

import (
	"errors"
	"strings"
	"testing"

	"github.com/packstring/packstring/internal/flags"
)

func TestRetarget(t *testing.T) {
	cases := []struct {
		name, raw, dev, bin, want string
		err                       error
	}{
		{
			name: "device only, keeps layout and comments",
			raw:  "${vk} --port ${PORT}\n  # on the XTX\n  -m D:\\m.gguf --device Vulkan0 -ngl 99\n",
			dev:  "Vulkan2",
			want: "${vk} --port ${PORT}\n  # on the XTX\n  -m D:\\m.gguf --device Vulkan2 -ngl 99\n",
		},
		{
			name: "new binary replaces a macro, = form",
			raw:  "${cuda} --port ${PORT} -m m.gguf --device=CUDA0",
			dev:  "Vulkan0", bin: `C:\b\b12627-vulkan\llama-server.exe`,
			want: `C:\b\b12627-vulkan\llama-server.exe --port ${PORT} -m m.gguf --device=Vulkan0`,
		},
		{
			name: "binary path with spaces is quoted",
			raw:  `"C:\old dir\llama-server.exe" -m m.gguf --device CUDA0`,
			dev:  "Vulkan0", bin: `C:\new dir\llama-server.exe`,
			want: `"C:\new dir\llama-server.exe" -m m.gguf --device Vulkan0`,
		},
		{
			name: "split flags removed when moving onto one GPU",
			raw:  "llama-server --port ${PORT} -m m.gguf --device Vulkan0,Vulkan2 -ngl 999 -sm layer -ts 60,40 -mg 0 -c 8192",
			dev:  "Vulkan2",
			want: "llama-server --port ${PORT} -m m.gguf --device Vulkan2 -ngl 999 -c 8192",
		},
		{
			name: "missing --device is added after the binary",
			raw:  "llama-server --port ${PORT} -m m.gguf",
			dev:  "CUDA0",
			want: "llama-server --device CUDA0 --port ${PORT} -m m.gguf",
		},
		{
			name: "split flag directly after binary keeps added device",
			raw:  "llama-server.exe -ts 60,40 -m x.gguf",
			dev:  "CUDA0",
			want: "llama-server.exe --device CUDA0 -m x.gguf",
		},
		{
			name: "device from a macro is refused",
			raw:  "x -m m.gguf --device ${gpu}",
			dev:  "CUDA0",
			err:  ErrMacroDevice,
		},
	}
	for _, c := range cases {
		got, err := Retarget(c.raw, c.dev, c.bin)
		if c.err != nil {
			if !errors.Is(err, c.err) {
				t.Errorf("%s: err = %v, want %v", c.name, err, c.err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s:\n got %q (%v)\nwant %q", c.name, got, err, c.want)
		}
		// Whatever we write must still parse to the device we meant.
		if p := Parse(Expand(got, "id", nil, map[string]string{"vk": "llama-server", "cuda": "llama-server"})); len(p.Devices) != 1 || p.Devices[0] != c.dev {
			t.Errorf("%s: reparsed devices = %v", c.name, p.Devices)
		}
	}
}

func TestTranslateLoadModeAcrossBuilds(t *testing.T) {
	modern := flags.Parse("--load-mode MODE\n--mmap, --no-mmap\n--direct-io, --no-direct-io\n--mlock\n")
	legacy := flags.Parse("--mmap, --no-mmap\n--direct-io, --no-direct-io\n--mlock\n")
	cases := []struct {
		name, raw, want string
		cat             flags.Catalogue
	}{
		{"old mmap to modern", "llama-server --mmap --model m.gguf", "llama-server --load-mode mmap --model m.gguf", modern},
		{"old direct io to modern", "llama-server --direct-io --model m.gguf", "llama-server --load-mode dio --model m.gguf", modern},
		{"modern none to old", "llama-server --load-mode none --model m.gguf", "llama-server --no-mmap --model m.gguf", legacy},
		{"modern dio to old is safe mmap", "llama-server --load-mode dio --model m.gguf", "llama-server --mmap --model m.gguf", legacy},
		{"modern mlock to old", "llama-server --load-mode mmap+mlock --model m.gguf", "llama-server --mmap --mlock --model m.gguf", legacy},
		{"old mmap mlock to modern", "llama-server --mmap --mlock --model m.gguf", "llama-server --load-mode mmap+mlock --model m.gguf", modern},
		{"old mlock alone to modern", "llama-server --mlock --model m.gguf", "llama-server --load-mode mlock --model m.gguf", modern},
		{"missing value keeps next flag", "llama-server --load-mode --model m.gguf", "llama-server --load-mode --model m.gguf", legacy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := TranslateLoadMode(tc.raw, tc.cat)
			if got != tc.want {
				t.Fatalf("TranslateLoadMode = %q, want %q", got, tc.want)
			}
		})
	}
	if got := TranslateLoadMode("llama-server --load-mode auto --model m.gguf", legacy); got != "llama-server --mmap --model m.gguf" {
		t.Fatalf("modern auto translation = %q", got)
	}
}

func TestTranslateLoadModeNeverLeavesLegacyDirectIO(t *testing.T) {
	directOnly := flags.Parse("--direct-io, --no-direct-io\n")
	for _, raw := range []string{
		"llama-server --load-mode dio --model m.gguf",
		"llama-server --direct-io --model m.gguf",
	} {
		got := TranslateLoadMode(raw, directOnly)
		if strings.Contains(got, "direct-io") || strings.Contains(got, "load-mode") {
			t.Fatalf("TranslateLoadMode(%q) = %q, contains an unsafe mode", raw, got)
		}
	}
}

func TestRetargetForBuildTranslatesLoadMode(t *testing.T) {
	legacy := flags.Parse("--mmap, --no-mmap\n--direct-io, --no-direct-io\n")
	got, err := RetargetForBuild("llama-server --load-mode dio --device CUDA0", "CUDA1", `C:\new\llama-server.exe`, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if got != `C:\new\llama-server.exe --mmap --device CUDA1` {
		t.Fatalf("RetargetForBuild = %q", got)
	}
}

func TestRewriteRoundTripKeepsUnrelatedArguments(t *testing.T) {
	raw := "llama-server --model \"C:\\models\\my model.gguf\" --port ${PORT} -c 4096 --batch-size=1024 --device Vulkan0\n# keep this\n --temp 0.7 --top-p 0.9 --repeat-penalty 1.1"
	c := Parse(raw)
	tuning := TuningFromCmd(c)
	tuning.Ctx = "8192"
	got, err := Rewrite(raw, tuning)
	if err != nil {
		t.Fatal(err)
	}
	want := "llama-server --model \"C:\\models\\my model.gguf\" --port ${PORT} -c 8192 --batch-size=1024 --device Vulkan0\n# keep this\n --temp 0.7 --top-p 0.9 --repeat-penalty 1.1"
	if got != want {
		t.Fatalf("Rewrite = %q\nwant   %q", got, want)
	}
	if reparsed := Parse(got); reparsed.Ctx != 8192 || reparsed.Model != `C:\models\my model.gguf` || reparsed.Temp != 0.7 || reparsed.TopP != 0.9 {
		t.Fatalf("reparsed = %+v", reparsed)
	}
}

func TestRewriteAddsMissingSettingsAndHandlesEquals(t *testing.T) {
	got, err := Rewrite("llama-server --model m.gguf --device CUDA0", Tuning{Batch: "2048", FlashAttn: "off", Threads: "16"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "llama-server --model m.gguf --device CUDA0 -b 2048 -fa off -t 16" {
		t.Errorf("Rewrite = %q", got)
	}
	got, err = Rewrite("llama-server --ctx-size=4096 --model m.gguf", Tuning{Ctx: "8192"})
	if err != nil || got != "llama-server --ctx-size=8192 --model m.gguf" {
		t.Errorf("equals rewrite = %q (%v)", got, err)
	}
	// A setting cleared in the dialog is removed, with its value.
	got, err = Rewrite("llama-server --ctx-size=4096 --model m.gguf -fa on -ngl 999", Tuning{GPULayers: "999"})
	if err != nil || got != "llama-server --model m.gguf -ngl 999" {
		t.Errorf("clear rewrite = %q (%v)", got, err)
	}
}

func TestRewriteDevicesPreservesSplitFlags(t *testing.T) {
	raw := "llama-server --model m.gguf --device Vulkan2,Vulkan0 -sm layer -ts 60,40"
	got, err := RewriteDevices(raw, []string{"Vulkan1", "Vulkan0"})
	if err != nil {
		t.Fatal(err)
	}
	want := "llama-server --model m.gguf --device Vulkan1,Vulkan0 -sm layer -ts 60,40"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRewriteChatTemplate(t *testing.T) {
	raw := `llama-server --model m.gguf --chat-template chatml --jinja`
	got, err := RewriteChatTemplate(raw, "qwen3", "")
	if err != nil || got != `llama-server --model m.gguf --chat-template qwen3 --jinja` {
		t.Fatalf("replace = %q (%v)", got, err)
	}
	got, err = RewriteChatTemplate(got, "", `C:\Models\Qwen3-Coder.jinja`)
	if err != nil || got != `llama-server --model m.gguf --chat-template-file C:\Models\Qwen3-Coder.jinja --jinja` {
		t.Fatalf("file = %q (%v)", got, err)
	}
	got, err = RewriteChatTemplate(got, "", "")
	if err != nil || got != `llama-server --model m.gguf --jinja` {
		t.Fatalf("remove = %q (%v)", got, err)
	}
	got, err = RewriteChatTemplate(`llama-server --model m.gguf`, "", `C:\Program Files\Qwen3-Coder.jinja`)
	if err != nil || got != `llama-server --model m.gguf --chat-template-file "C:\Program Files\Qwen3-Coder.jinja" --jinja` {
		t.Fatalf("spaces = %q (%v)", got, err)
	}
	// A bare flag with no value is replaced whole, and the next flag is kept.
	got, err = RewriteChatTemplate(`llama-server --chat-template --jinja`, "", `C:\x.jinja`)
	if err != nil || got != `llama-server --chat-template-file C:\x.jinja --jinja` {
		t.Fatalf("bare flag = %q (%v)", got, err)
	}
	got, err = RewriteChatTemplate(`llama-server --model m.gguf --chat-template`, "", `C:\x.jinja`)
	if err != nil || got != `llama-server --model m.gguf --chat-template-file C:\x.jinja --jinja` {
		t.Fatalf("bare last flag = %q (%v)", got, err)
	}
}

func TestRetargetDevicesPreservesSplitFlagsAndChangesBinary(t *testing.T) {
	raw := `"C:\old dir\llama-server.exe" --model m.gguf --device Vulkan2,Vulkan0 -sm layer -ts 60,40`
	got, err := RetargetDevices(raw, []string{"CUDA0", "CUDA1"}, `C:\new dir\llama-server.exe`)
	if err != nil {
		t.Fatal(err)
	}
	want := `"C:\new dir\llama-server.exe" --model m.gguf --device CUDA0,CUDA1 -sm layer -ts 60,40`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRewriteLogVerbosity(t *testing.T) {
	cases := []struct {
		name, raw, want string
	}{
		{"adds flag", "llama-server --model m.gguf\n# keep", "llama-server --model m.gguf -lv 4\n# keep"},
		{"raises short form", "llama-server --model m.gguf -lv 3", "llama-server --model m.gguf -lv 4"},
		{"keeps higher long form", "llama-server --model m.gguf --log-verbosity=5", "llama-server --model m.gguf --log-verbosity=5"},
		{"raises equals", "llama-server --model m.gguf --verbosity=2", "llama-server --model m.gguf --verbosity=4"},
		{"keeps layout", "llama-server\n  --model m.gguf\n  --verbosity 1\n", "llama-server\n  --model m.gguf\n  --verbosity 4\n"},
		{"refuses macro value", "llama-server --model m.gguf --verbosity ${LEVEL}", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := RewriteLogVerbosity(tc.raw, 4)
			if tc.want == "" {
				if !errors.Is(err, ErrMacroLogVerbosity) {
					t.Fatalf("err = %v, want %v", err, ErrMacroLogVerbosity)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q (%v), want %q", got, err, tc.want)
			}
			parsed := Parse(got)
			if !parsed.HasLogVerbosity || parsed.LogVerbosity < 4 {
				t.Fatalf("reparsed command = %+v", parsed)
			}
		})
	}
}

func TestRewriteLogVerbosityKeepsVerbose(t *testing.T) {
	for _, raw := range []string{"llama-server -m a.gguf -v", "llama-server --verbose -m a.gguf", "llama-server -m a.gguf --log-verbose"} {
		got, err := RewriteLogVerbosity(raw, 4)
		if err != nil || got != raw {
			t.Fatalf("%q -> %q, %v; want unchanged", raw, got, err)
		}
	}
}
