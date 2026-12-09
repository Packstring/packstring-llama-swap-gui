package llamaswap

import (
	"errors"
	"reflect"
	"testing"
)

func TestUpdateRollsBackWhenHealthFails(t *testing.T) {
	var calls []string
	hooks := Hooks{
		Stop:    func() error { calls = append(calls, "stop"); return nil },
		Swap:    func() error { calls = append(calls, "swap"); return nil },
		Start:   func() error { calls = append(calls, "start"); return nil },
		Health:  func() error { calls = append(calls, "health"); return errors.New("bad /v1/models") },
		Restore: func() error { calls = append(calls, "restore"); return nil },
	}
	if err := Update(hooks); err == nil {
		t.Fatal("health failure was accepted")
	}
	if want := []string{"stop", "swap", "start", "health", "restore", "start"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestRollbackRequiresTheBackupAndRestarts(t *testing.T) {
	var restored, started bool
	err := Rollback(Hooks{
		Stop:    func() error { return nil },
		Swap:    func() error { return nil },
		Start:   func() error { started = true; return nil },
		Health:  func() error { return nil },
		Restore: func() error { restored = true; return nil },
	})
	if err != nil || !restored || !started {
		t.Fatalf("rollback = %v, restored=%v started=%v", err, restored, started)
	}
}
