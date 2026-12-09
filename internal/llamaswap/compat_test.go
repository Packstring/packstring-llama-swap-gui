package llamaswap

import "testing"

func TestCompatibilityUsesTestedVersionsAndMinimum(t *testing.T) {
	if got := Compatibility("v279"); got != "tested against v277 and v279" {
		t.Fatalf("tested version compatibility = %q", got)
	}
	if got := VersionWarning("v273"); got == "" {
		t.Fatal("expected warning for an older version")
	}
	if got := VersionWarning("v274"); got != "" {
		t.Fatalf("minimum version warning = %q", got)
	}
	if got := Compatibility("v280"); got == "" || got == Compatibility("v279") {
		t.Fatalf("newer version compatibility = %q", got)
	}
}

func TestManagedBy(t *testing.T) {
	for path, want := range map[string]string{
		`C:\Users\me\AppData\Local\Microsoft\WinGet\Packages\mostlygeek.llama-swap_Microsoft.Winget.Source_8wekyb3d8bbwe\llama-swap.exe`: "winget",
		`C:\Users\me\AppData\Local\Microsoft\WinGet\Links\llama-swap.exe`:                                                                "winget",
		`C:\Users\me\scoop\apps\llama-swap\current\llama-swap.exe`:                                                                       "Scoop",
		`C:\Users\me\scoop\shims\llama-swap.exe`:                                                                                         "Scoop",
		`C:\Users\me\AppData\Local\Packstring\llama-swap\llama-swap.exe`:                                                                 "",
		`D:\tools\llama-swap\llama-swap.exe`:                                                                                             "",
	} {
		if got := ManagedBy(path); got != want {
			t.Errorf("ManagedBy(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestIsNewer(t *testing.T) {
	if !IsNewer("v280", "v279") || IsNewer("v279", "v280") || IsNewer("v279", "279") || IsNewer("v280", "") {
		t.Fatal("IsNewer ordering is wrong")
	}
}
