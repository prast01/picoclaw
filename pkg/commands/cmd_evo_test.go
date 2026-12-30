package commands

import (
	"context"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/evolution"
)

func TestEvoCommand_StatusAndDrafts(t *testing.T) {
	ws := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = ws
	cfg.Evolution.Enabled = true
	cfg.Evolution.Mode = "draft"

	paths := evolution.NewPaths(ws, cfg.Evolution.StateDir)
	store := evolution.NewStore(paths)
	if err := store.SaveDrafts([]evolution.SkillDraft{
		{
			ID:              "d1",
			TargetSkillName: "weather",
			DraftType:       evolution.DraftTypeShortcut,
			ChangeKind:      evolution.ChangeKindAppend,
			Status:          evolution.DraftStatusCandidate,
			HumanSummary:    "add compact forecast table",
		},
		{
			ID:              "d2",
			TargetSkillName: "cleanup",
			DraftType:       evolution.DraftTypeShortcut,
			ChangeKind:      evolution.ChangeKindAppend,
			Status:          evolution.DraftStatusQuarantined,
			HumanSummary:    "unsafe cleanup",
			ReviewNotes:     []string{"destructive shell instruction"},
		},
	}); err != nil {
		t.Fatalf("SaveDrafts: %v", err)
	}

	rt := &Runtime{Config: cfg}
	def := evoCommand()

	var statusReply string
	if err := def.Handler(context.Background(), Request{
		Text:  "/evo status",
		Reply: func(s string) error { statusReply = s; return nil },
	}, rt); err != nil {
		t.Fatalf("status handler: %v", err)
	}
	if !strings.Contains(statusReply, "Mode: draft") || !strings.Contains(statusReply, "1 candidate, 1 quarantined") {
		t.Fatalf("unexpected status reply: %s", statusReply)
	}

	var draftsReply string
	if err := def.Handler(context.Background(), Request{
		Text:  "/evo drafts",
		Reply: func(s string) error { draftsReply = s; return nil },
	}, rt); err != nil {
		t.Fatalf("drafts handler: %v", err)
	}
	if !strings.Contains(draftsReply, "[candidate] d1 -> weather") || !strings.Contains(draftsReply, "[quarantined] d2 -> cleanup") {
		t.Fatalf("unexpected drafts reply: %s", draftsReply)
	}
}
