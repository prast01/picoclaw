package updater

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LocalUpdateOptions configures atomic binary replacement with optional
// systemd --user restart, health verification, rollback, and .bak cleanup.
type LocalUpdateOptions struct {
	SrcPath     string
	TargetPath  string
	ServiceName string

	// Hooks for testing; default implementations run real binary/systemctl checks.
	ValidateFn  func(path string) error
	HasUnitFn   func(serviceName string) bool
	RestartFn   func(serviceName string) error
	IsActiveFn  func(serviceName string) bool
	HealthTries int
	HealthDelay time.Duration
}

// ApplyLocalBinaryUpdate replaces TargetPath with SrcPath atomically, restarts
// ServiceName if installed, rolls back from .bak on failure, and removes .bak
// once the update succeeds.
func ApplyLocalBinaryUpdate(opts LocalUpdateOptions) error {
	src := strings.TrimSpace(opts.SrcPath)
	target := strings.TrimSpace(opts.TargetPath)
	if src == "" {
		return fmt.Errorf("source binary path is required")
	}
	if target == "" {
		return fmt.Errorf("target binary path is required")
	}

	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("source binary not accessible: %w", err)
	}
	if !srcInfo.Mode().IsRegular() {
		return fmt.Errorf("source path %q is not a regular file", src)
	}

	validateFn := opts.ValidateFn
	if validateFn == nil {
		validateFn = defaultValidateBinary
	}
	if err := validateFn(src); err != nil {
		return fmt.Errorf("new binary failed pre-flight validation: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("failed to create target directory: %w", err)
	}

	bakPath := target + ".bak"
	tmpPath := target + ".new"
	hadExisting := false

	if _, statErr := os.Stat(target); statErr == nil {
		hadExisting = true
		if err := copyFileAtomic(target, bakPath, 0o755); err != nil {
			return fmt.Errorf("failed to back up existing binary: %w", err)
		}
	}

	if err := copyFileAtomic(src, tmpPath, 0o755); err != nil {
		_ = os.Remove(bakPath)
		return fmt.Errorf("failed to stage new binary: %w", err)
	}

	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		_ = os.Remove(bakPath)
		return fmt.Errorf("failed to swap binary into place: %w", err)
	}

	hasUnitFn := opts.HasUnitFn
	if hasUnitFn == nil {
		hasUnitFn = defaultHasSystemdUserUnit
	}
	restartFn := opts.RestartFn
	if restartFn == nil {
		restartFn = defaultRestartSystemdUser
	}
	isActiveFn := opts.IsActiveFn
	if isActiveFn == nil {
		isActiveFn = defaultIsActiveSystemdUser
	}
	tries := opts.HealthTries
	if tries <= 0 {
		tries = 5
	}
	delay := opts.HealthDelay
	if delay <= 0 {
		delay = 500 * time.Millisecond
	}

	if opts.ServiceName != "" && hasUnitFn(opts.ServiceName) {
		restartErr := restartFn(opts.ServiceName)
		healthy := false
		if restartErr == nil {
			for i := 0; i < tries; i++ {
				if isActiveFn(opts.ServiceName) {
					healthy = true
					break
				}
				if i < tries-1 {
					time.Sleep(delay)
				}
			}
		}
		if !healthy {
			if hadExisting {
				_ = os.Rename(bakPath, target)
				_ = restartFn(opts.ServiceName)
			}
			if restartErr != nil {
				return fmt.Errorf("service %s restart failed (rolled back): %w", opts.ServiceName, restartErr)
			}
			return fmt.Errorf("service %s failed health check after restart (rolled back)", opts.ServiceName)
		}
	}

	// Clean up backup only after update and service health check have succeeded.
	if hadExisting {
		_ = os.Remove(bakPath)
	}
	return nil
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Chmod(dst, mode)
}

func defaultValidateBinary(path string) error {
	if err := os.Chmod(path, 0o755); err != nil {
		return err
	}
	cmd := exec.Command(path, "version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func defaultHasSystemdUserUnit(serviceName string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	unitPath := filepath.Join(home, ".config", "systemd", "user", serviceName)
	_, err = os.Stat(unitPath)
	return err == nil
}

func defaultRestartSystemdUser(serviceName string) error {
	cmd := exec.Command("systemctl", "--user", "restart", serviceName)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func defaultIsActiveSystemdUser(serviceName string) bool {
	cmd := exec.Command("systemctl", "--user", "is-active", "--quiet", serviceName)
	return cmd.Run() == nil
}
