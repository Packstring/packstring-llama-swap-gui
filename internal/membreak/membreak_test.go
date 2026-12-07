package membreak

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFixtures(t *testing.T) {
	cases := []struct {
		name  string
		want  map[string]Device
		host  int
		total int
	}{
		{"cuda split", map[string]Device{
			"CUDA0":      {Name: "CUDA0", WeightsMiB: 11241, KVMiB: 1536, ComputeMiB: 384},
			"CUDA1":      {Name: "CUDA1", WeightsMiB: 8460, KVMiB: 1024, ComputeMiB: 320},
			"CUDA0_Host": {Name: "CUDA0_Host", OtherMiB: 64},
		}, 64, 23029},
		{"rocm", map[string]Device{
			"ROCm0":      {Name: "ROCm0", WeightsMiB: 18432, KVMiB: 2048, ComputeMiB: 512},
			"ROCm0_Host": {Name: "ROCm0_Host", ComputeMiB: 96},
		}, 96, 21088},
		{"vulkan split", map[string]Device{
			"Vulkan0":      {Name: "Vulkan0", WeightsMiB: 13100, KVMiB: 1700, ComputeMiB: 420},
			"Vulkan1":      {Name: "Vulkan1", WeightsMiB: 9800, KVMiB: 1133, ComputeMiB: 360},
			"Vulkan0_Host": {Name: "Vulkan0_Host", OtherMiB: 48},
			"Vulkan1_Host": {Name: "Vulkan1_Host", OtherMiB: 48},
		}, 96, 26609},
		{"draft", map[string]Device{
			"CUDA0": {Name: "CUDA0", WeightsMiB: 7200, KVMiB: 1024, ComputeMiB: 256, DraftMiB: 820},
		}, 0, 9300},
		{"vision", map[string]Device{
			"Vulkan0": {Name: "Vulkan0", WeightsMiB: 7900, KVMiB: 768, ComputeMiB: 220},
			"CPU":     {Name: "CPU", VisionMiB: 512},
		}, 512, 9400},
		{"cpu moe", map[string]Device{
			"CUDA0":      {Name: "CUDA0", WeightsMiB: 10100, KVMiB: 896, ComputeMiB: 288},
			"CPU_Mapped": {Name: "CPU_Mapped", WeightsMiB: 5120},
			"CPU":        {Name: "CPU", ComputeMiB: 160},
		}, 5280, 16564},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", tc.name+".log"))
			if err != nil {
				// Fixture names use hyphens while the table labels are readable.
				name := map[string]string{"cuda split": "cuda-split", "vulkan split": "vulkan-split", "cpu moe": "cpu-moe"}[tc.name]
				b, err = os.ReadFile(filepath.Join("testdata", name+".log"))
			}
			if err != nil {
				t.Fatal(err)
			}
			got := Parse(string(b))
			if got.HostMiB != tc.host || got.TotalMiB != tc.total {
				t.Fatalf("summary = %+v, want host %d total %d", got, tc.host, tc.total)
			}
			if len(got.Devices) != len(tc.want) {
				t.Fatalf("devices = %+v, want %d devices", got.Devices, len(tc.want))
			}
			for _, d := range got.Devices {
				if d != tc.want[d.Name] {
					t.Errorf("%s = %+v, want %+v", d.Name, d, tc.want[d.Name])
				}
			}
		})
	}
}

func TestUnknownLinesAreIgnoredAndPartialResultsAreReturned(t *testing.T) {
	got := Parse("load_tensors: Vulkan0 model buffer size = 10 MiB\nnot a llama line\n")
	if got.TotalMiB != 10 || len(got.Devices) != 1 {
		t.Fatalf("partial parse = %+v", got)
	}
}

func TestUnitsAndHostNames(t *testing.T) {
	got := Parse("load_tensors: CPU model buffer size = 1.5 GiB\nllama_context: SYCL0_Host output buffer size = 2 MB\n")
	if got.HostMiB != 1538 || got.TotalMiB != 1538 {
		t.Fatalf("units = %+v", got)
	}
}

func TestDraftPathWithSpacesSelectsDraftSection(t *testing.T) {
	got := Parse("llama_model_loader: loading model 'D:\\\\models\\\\main model.gguf'\n" +
		"load_tensors: CUDA0 model buffer size = 100 MiB\n" +
		"llama_model_loader: loading draft model 'D:\\\\models\\\\small draft.gguf'\n" +
		"load_tensors: CUDA0 model buffer size = 20 MiB\n")
	if len(got.Devices) != 1 || got.Devices[0].WeightsMiB != 100 || got.Devices[0].DraftMiB != 20 {
		t.Fatalf("draft with spaces = %+v", got)
	}
}

func TestRealVerbosityLogs(t *testing.T) {
	for _, tc := range []struct {
		name       string
		weights    int
		kv         int
		compute    int
		vision     int
		host       int
		total      int
		wantDevice string
	}{
		{name: "cuda-vision-lv4.log", weights: 137, kv: 23, compute: 15, vision: 21, host: 39, total: 235, wantDevice: "CUDA0"},
		{name: "cuda-vision-lv3.log", total: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, err := os.ReadFile(filepath.Join("testdata", tc.name))
			if err != nil {
				t.Fatal(err)
			}
			got := Parse(string(text))
			if got.TotalMiB != tc.total || got.HostMiB != tc.host {
				t.Fatalf("summary = %+v, want total %d host %d", got, tc.total, tc.host)
			}
			if tc.total == 0 {
				if len(got.Devices) != 0 {
					t.Fatalf("verbosity 3 unexpectedly produced devices: %+v", got.Devices)
				}
				return
			}
			var cuda Device
			for _, d := range got.Devices {
				if d.Name == tc.wantDevice {
					cuda = d
				}
			}
			if cuda.WeightsMiB != tc.weights || cuda.KVMiB != tc.kv || cuda.ComputeMiB != tc.compute || cuda.VisionMiB != tc.vision {
				t.Fatalf("CUDA0 = %+v, want weights %d kv %d compute %d vision %d", cuda, tc.weights, tc.kv, tc.compute, tc.vision)
			}
		})
	}
}
