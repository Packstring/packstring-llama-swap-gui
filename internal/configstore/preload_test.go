package configstore

import (
	"reflect"
	"testing"
)

func TestStartupPreloadPreservesOrder(t *testing.T) {
	got, err := StartupPreload("hooks:\n  on_startup:\n    preload: [second, first, second]\n")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"second", "first", "second"}) {
		t.Fatalf("preload = %#v", got)
	}
}

func TestStartupPreloadMissingIsEmpty(t *testing.T) {
	got, err := StartupPreload("models: {}\n")
	if err != nil || len(got) != 0 {
		t.Fatalf("preload = %#v, err = %v", got, err)
	}
}
