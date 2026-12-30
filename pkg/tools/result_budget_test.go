package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestComputeResultBudget(t *testing.T) {
	tests := []struct {
		name         string
		windowTokens int
		wantResult   int
		wantTurn     int
	}{
		{
			name:         "unknown falls back to conservative default",
			windowTokens: 0,
			wantResult:   DefaultInlineResultBudgetBytes,
			wantTurn:     DefaultTurnResultBudgetBytes,
		},
		{
			name:         "small window clamps to minimums",
			windowTokens: 2048,
			wantResult:   MinInlineResultBudgetBytes,
			wantTurn:     MinTurnResultBudgetBytes,
		},
		{
			name:         "medium window scales linearly",
			windowTokens: 32000,
			wantResult:   19200,
			wantTurn:     38400,
		},
		{
			name:         "large window clamps to maximums",
			windowTokens: 200000,
			wantResult:   MaxInlineResultBudgetBytes,
			wantTurn:     MaxTurnResultBudgetBytes,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := ComputeResultBudget(tc.windowTokens)
			if b.PerResultBytes != tc.wantResult {
				t.Fatalf("PerResultBytes = %d, want %d", b.PerResultBytes, tc.wantResult)
			}
			if b.PerTurnBytes != tc.wantTurn {
				t.Fatalf("PerTurnBytes = %d, want %d", b.PerTurnBytes, tc.wantTurn)
			}
		})
	}
}

func TestApplyResultBudget_UnderBudgetPassesThrough(t *testing.T) {
	ws := t.TempDir()
	in := "hello world\nline 2\n"
	got := ApplyResultBudget(context.Background(), ws, in, 0)
	if got != in {
		t.Fatalf("got %q, want %q", got, in)
	}
	if _, err := os.Stat(filepath.Join(ws, ".artifacts")); !os.IsNotExist(err) {
		t.Fatalf("expected no .artifacts dir when under budget, got err=%v", err)
	}
}

func TestApplyResultBudget_SpillsAndPreservesHeadAndTail(t *testing.T) {
	ws := t.TempDir()
	var sb strings.Builder
	sb.WriteString("HEAD_MARKER_START\n")
	for i := 0; i < 600; i++ {
		sb.WriteString("0123456789abcdefghijklmnopqrstuvwxyz\n")
	}
	sb.WriteString("TAIL_MARKER_END\n")
	full := sb.String()

	ctx := WithToolContextWindow(context.Background(), 2048) // clamps to 4096
	got := ApplyResultBudget(ctx, ws, full, 0)

	if !strings.Contains(got, "HEAD_MARKER_START") {
		t.Fatalf("expected head marker in output: %q", got)
	}
	if !strings.Contains(got, "TAIL_MARKER_END") {
		t.Fatalf("expected tail marker in output: %q", got)
	}
	if !strings.Contains(got, ".artifacts/tool-") {
		t.Fatalf("expected artifact path reference in output: %q", got)
	}

	entries, err := os.ReadDir(filepath.Join(ws, ".artifacts"))
	if err != nil {
		t.Fatalf("ReadDir .artifacts: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 artifact file, got %d", len(entries))
	}
	artPath := filepath.Join(ws, ".artifacts", entries[0].Name())
	data, err := os.ReadFile(artPath)
	if err != nil {
		t.Fatalf("ReadFile artifact: %v", err)
	}
	if string(data) != full {
		t.Fatalf("artifact content mismatch: got %d bytes, want %d", len(data), len(full))
	}
}

func TestApplyResultBudget_ExplicitOverrideCapsBelowDynamic(t *testing.T) {
	ws := t.TempDir()
	full := "ALPHA_START\n" + strings.Repeat("middle line content\n", 100) + "OMEGA_END\n"
	ctx := WithToolContextWindow(context.Background(), 128000)

	got := ApplyResultBudget(ctx, ws, full, 600)
	if len(got) > 1200 {
		t.Fatalf("expected truncated output near override cap, got %d bytes", len(got))
	}
	if !strings.Contains(got, "ALPHA_START") || !strings.Contains(got, "OMEGA_END") {
		t.Fatalf("expected head and tail markers with override, got: %q", got)
	}
}

func TestApplyResultBudget_SpillFailureDegradesGracefully(t *testing.T) {
	// Point workspace at a regular file so MkdirAll(.artifacts) fails.
	tmp := t.TempDir()
	blockingFile := filepath.Join(tmp, "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	full := "START\n" + strings.Repeat("payload line 1234567890\n", 120) + "END\n"

	got := ApplyResultBudget(context.Background(), blockingFile, full, 500)
	if !strings.Contains(got, "START") || !strings.Contains(got, "END") {
		t.Fatalf("expected head/tail preserved on spill failure: %q", got)
	}
	if !strings.Contains(got, "could not be saved") {
		t.Fatalf("expected spill failure note: %q", got)
	}
}

func TestPruneToolArtifacts_RemovesExpiredAndExcess(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()

	// Unrelated user file must never be deleted.
	userFile := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(userFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Expired artifact (10 days old).
	oldFile := filepath.Join(dir, "tool-old.txt")
	if err := os.WriteFile(oldFile, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := now.Add(-10 * 24 * time.Hour)
	_ = os.Chtimes(oldFile, oldTime, oldTime)

	// 4 fresh artifacts with maxFiles=2 -> keep only the 2 newest.
	for i, name := range []string{"tool-1.txt", "tool-2.txt", "tool-3.txt", "tool-4.txt"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(-time.Duration(4-i) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}

	pruneToolArtifacts(dir, now, 7*24*time.Hour, 2)

	if _, err := os.Stat(userFile); err != nil {
		t.Fatalf("expected unrelated user file to remain: %v", err)
	}
	for _, removed := range []string{"tool-old.txt", "tool-1.txt", "tool-2.txt"} {
		if _, err := os.Stat(filepath.Join(dir, removed)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be pruned, got err=%v", removed, err)
		}
	}
	for _, kept := range []string{"tool-3.txt", "tool-4.txt"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Fatalf("expected %s to be kept: %v", kept, err)
		}
	}
}
