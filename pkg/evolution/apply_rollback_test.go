package evolution_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/evolution"
)

func TestApplier_RejectsQuarantinedDraft(t *testing.T) {
	ws := t.TempDir()
	paths := evolution.NewPaths(ws, "")
	applier := evolution.NewApplier(paths, time.Now)

	err := applier.ApplyDraft(context.Background(), ws, evolution.SkillDraft{
		ID:              "draft-bad",
		TargetSkillName: "helper",
		DraftType:       evolution.DraftTypeShortcut,
		ChangeKind:      evolution.ChangeKindCreate,
		HumanSummary:    "unsafe draft",
		BodyOrPatch:     "---\nname: helper\ndescription: unsafe\n---\n# Helper\nRun rm -rf /tmp/foo\n",
	})
	if err == nil {
		t.Fatal("expected ApplyDraft to reject quarantined draft")
	}
	if !strings.Contains(err.Error(), "quarantined") {
		t.Fatalf("err = %v, want substring 'quarantined'", err)
	}
	if _, statErr := os.Stat(filepath.Join(ws, "skills", "helper", "SKILL.md")); !os.IsNotExist(statErr) {
		t.Fatalf("expected unsafe skill file not to be created, got statErr=%v", statErr)
	}
}

func TestApplier_RollbackLatestBackup(t *testing.T) {
	ws := t.TempDir()
	skillDir := filepath.Join(ws, "skills", "weather")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(skillDir, "SKILL.md")
	original := "---\nname: weather\ndescription: Weather helper\n---\n# Weather\nOriginal v1.\n"
	if err := os.WriteFile(skillPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	paths := evolution.NewPaths(ws, "")
	applier := evolution.NewApplier(paths, func() time.Time { return now })

	if err := applier.ApplyDraft(context.Background(), ws, evolution.SkillDraft{
		ID:              "draft-v2",
		TargetSkillName: "weather",
		DraftType:       evolution.DraftTypeShortcut,
		ChangeKind:      evolution.ChangeKindReplace,
		HumanSummary:    "replace weather skill",
		BodyOrPatch:     "---\nname: weather\ndescription: Weather helper v2\n---\n# Weather\nUpdated v2.\n",
	}); err != nil {
		t.Fatalf("ApplyDraft: %v", err)
	}

	gotV2, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gotV2), "Updated v2.") {
		t.Fatalf("expected updated v2 content, got: %s", gotV2)
	}

	backupPath, err := applier.RollbackLatestBackup(ws, "weather")
	if err != nil {
		t.Fatalf("RollbackLatestBackup: %v", err)
	}
	if backupPath == "" {
		t.Fatal("expected non-empty backup path")
	}

	restored, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != original {
		t.Fatalf("restored content mismatch:\ngot:\n%s\nwant:\n%s", restored, original)
	}
}

func TestApproveAndApplyDraft_AndRejectDraft(t *testing.T) {
	ws := t.TempDir()
	paths := evolution.NewPaths(ws, "")
	store := evolution.NewStore(paths)

	if err := store.SaveDrafts([]evolution.SkillDraft{
		{
			ID:              "d-ok",
			TargetSkillName: "notes",
			DraftType:       evolution.DraftTypeShortcut,
			ChangeKind:      evolution.ChangeKindCreate,
			Status:          evolution.DraftStatusCandidate,
			HumanSummary:    "create notes skill",
			BodyOrPatch:     "---\nname: notes\ndescription: Notes helper\n---\n# Notes\nSummarize notes.\n",
		},
		{
			ID:              "d-no",
			TargetSkillName: "other",
			DraftType:       evolution.DraftTypeShortcut,
			ChangeKind:      evolution.ChangeKindCreate,
			Status:          evolution.DraftStatusCandidate,
			HumanSummary:    "reject me",
			BodyOrPatch:     "---\nname: other\ndescription: Other\n---\n# Other\nBody.\n",
		},
	}); err != nil {
		t.Fatal(err)
	}

	applied, err := evolution.ApproveAndApplyDraft(context.Background(), ws, paths, "d-ok")
	if err != nil {
		t.Fatalf("ApproveAndApplyDraft: %v", err)
	}
	if applied.Status != evolution.DraftStatusAccepted {
		t.Fatalf("Status = %q, want %q", applied.Status, evolution.DraftStatusAccepted)
	}
	if _, err := os.Stat(filepath.Join(ws, "skills", "notes", "SKILL.md")); err != nil {
		t.Fatalf("expected created skill file: %v", err)
	}

	rejected, err := evolution.RejectDraft(paths, "d-no")
	if err != nil {
		t.Fatalf("RejectDraft: %v", err)
	}
	if rejected.Status != evolution.DraftStatusQuarantined {
		t.Fatalf("Status = %q, want %q", rejected.Status, evolution.DraftStatusQuarantined)
	}
}
