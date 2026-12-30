package updater

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestApplyLocalBinaryUpdate_SuccessRemovesBackup(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "picacyuh")
	src := filepath.Join(dir, "new-picacyuh")

	if err := os.WriteFile(target, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("new-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	restarted := false
	err := ApplyLocalBinaryUpdate(LocalUpdateOptions{
		SrcPath:     src,
		TargetPath:  target,
		ServiceName: "picacyuh-gateway.service",
		ValidateFn:  func(string) error { return nil },
		HasUnitFn:   func(string) bool { return true },
		RestartFn:   func(string) error { restarted = true; return nil },
		IsActiveFn:  func(string) bool { return true },
		HealthTries: 2,
		HealthDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("ApplyLocalBinaryUpdate: %v", err)
	}
	if !restarted {
		t.Fatal("expected systemd restart to be called")
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new-binary" {
		t.Fatalf("target content = %q, want %q", got, "new-binary")
	}

	if _, err := os.Stat(target + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("expected .bak to be removed after successful update, got err=%v", err)
	}
}

func TestApplyLocalBinaryUpdate_RollbackOnHealthFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "picacyuh")
	src := filepath.Join(dir, "bad-picacyuh")

	if err := os.WriteFile(target, []byte("good-old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("broken-new"), 0o755); err != nil {
		t.Fatal(err)
	}

	restarts := 0
	err := ApplyLocalBinaryUpdate(LocalUpdateOptions{
		SrcPath:     src,
		TargetPath:  target,
		ServiceName: "picacyuh-gateway.service",
		ValidateFn:  func(string) error { return nil },
		HasUnitFn:   func(string) bool { return true },
		RestartFn:   func(string) error { restarts++; return nil },
		IsActiveFn:  func(string) bool { return false },
		HealthTries: 2,
		HealthDelay: time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback error, got: %v", err)
	}
	if restarts < 2 {
		t.Fatalf("expected restart for new + rollback, got %d", restarts)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "good-old" {
		t.Fatalf("expected rolled-back binary content %q, got %q", "good-old", got)
	}
}

func TestApplyLocalBinaryUpdate_ValidationFailureLeavesTargetUntouched(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "picacyuh")
	src := filepath.Join(dir, "corrupt")

	if err := os.WriteFile(target, []byte("stable"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := ApplyLocalBinaryUpdate(LocalUpdateOptions{
		SrcPath:    src,
		TargetPath: target,
		ValidateFn: func(string) error { return errors.New("exec format error") },
	})
	if err == nil {
		t.Fatal("expected validation error")
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "stable" {
		t.Fatalf("expected target untouched, got %q", got)
	}
}
