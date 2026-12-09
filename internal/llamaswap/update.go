package llamaswap

import (
	"errors"
	"fmt"
)

// Hooks are the lifecycle operations around a binary swap. The state machine
// is deliberately independent of Windows, HTTP and process implementation.
type Hooks struct {
	Stop    func() error
	Swap    func() error
	Start   func() error
	Health  func() error
	Restore func() error
}

func validateHooks(h Hooks) error {
	if h.Stop == nil || h.Swap == nil || h.Start == nil || h.Health == nil || h.Restore == nil {
		return errors.New("llama-swap update hooks are incomplete")
	}
	return nil
}

// Update swaps a staged binary and automatically restores the backup if the
// new process cannot start or pass its health/version check.
func Update(h Hooks) error {
	if err := validateHooks(h); err != nil {
		return err
	}
	if err := h.Stop(); err != nil {
		return fmt.Errorf("stop llama-swap: %w", err)
	}
	if err := h.Swap(); err != nil {
		return rollback(h, fmt.Errorf("replace llama-swap: %w", err))
	}
	if err := h.Start(); err != nil {
		return rollback(h, fmt.Errorf("start updated llama-swap: %w", err))
	}
	if err := h.Health(); err != nil {
		return rollback(h, fmt.Errorf("updated llama-swap health check: %w", err))
	}
	return nil
}

// Rollback restores the last backup and starts the previous binary again.
func Rollback(h Hooks) error {
	if err := validateHooks(h); err != nil {
		return err
	}
	if err := h.Stop(); err != nil {
		return fmt.Errorf("stop llama-swap for rollback: %w", err)
	}
	if err := h.Restore(); err != nil {
		return fmt.Errorf("restore llama-swap backup: %w", err)
	}
	if err := h.Start(); err != nil {
		return fmt.Errorf("start rolled-back llama-swap: %w", err)
	}
	return nil
}

func rollback(h Hooks, cause error) error {
	restoreErr := h.Restore()
	startErr := h.Start()
	return errors.Join(cause, restoreErr, startErr)
}
