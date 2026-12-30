package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGetHome_PrefersPicacyuhWithFallbackToPicoclaw(t *testing.T) {
	t.Setenv("PICACYUH_HOME", "")
	t.Setenv(EnvHome, "")

	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	// Neither exists -> defaults to ~/.picacyuh.
	wantFresh := filepath.Join(fakeHome, ".picacyuh")
	if got := GetHome(); got != wantFresh {
		t.Fatalf("fresh: got %q, want %q", got, wantFresh)
	}

	// Only ~/.picoclaw exists -> falls back to ~/.picoclaw.
	legacy := filepath.Join(fakeHome, ".picoclaw")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := GetHome(); got != legacy {
		t.Fatalf("fallback: got %q, want %q", got, legacy)
	}

	// Both exist -> prefers ~/.picacyuh.
	if err := os.MkdirAll(wantFresh, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := GetHome(); got != wantFresh {
		t.Fatalf("both exist: got %q, want %q", got, wantFresh)
	}

	// PICOCLAW_HOME still overrides.
	override := filepath.Join(fakeHome, "custom-legacy")
	t.Setenv(EnvHome, override)
	if got := GetHome(); got != override {
		t.Fatalf("PICOCLAW_HOME override: got %q, want %q", got, override)
	}

	// PICACYUH_HOME takes highest precedence.
	override2 := filepath.Join(fakeHome, "custom-picacyuh")
	t.Setenv("PICACYUH_HOME", override2)
	if got := GetHome(); got != override2 {
		t.Fatalf("PICACYUH_HOME override: got %q, want %q", got, override2)
	}
}
