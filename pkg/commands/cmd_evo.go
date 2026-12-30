package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/evolution"
)

func evoCommand() Definition {
	return Definition{
		Name:        "evo",
		Description: "Inspect self-evolution status, drafts, or roll back a skill backup",
		Usage:       "/evo [status|drafts|rollback <skill>]",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.Config == nil {
				return req.Reply(unavailableMsg)
			}
			ws := rt.Config.WorkspacePath()
			paths := evolution.NewPaths(ws, rt.Config.Evolution.StateDir)
			store := evolution.NewStore(paths)

			fields := strings.Fields(strings.TrimSpace(req.Text))
			sub := "status"
			if len(fields) >= 2 {
				sub = strings.ToLower(fields[1])
			}

			switch sub {
			case "status":
				return replyEvoStatus(req, rt, paths, store)
			case "drafts":
				return replyEvoDrafts(req, store)
			case "rollback":
				if len(fields) < 3 {
					return req.Reply("Usage: /evo rollback <skill>")
				}
				skillName := strings.TrimSpace(fields[2])
				backupPath, err := evolution.NewApplier(paths, nil).RollbackLatestBackup(ws, skillName)
				if err != nil {
					return req.Reply(fmt.Sprintf("Rollback failed: %v", err))
				}
				return req.Reply(fmt.Sprintf("Rolled back skill %q from backup: %s", skillName, backupPath))
			default:
				return req.Reply("Usage: /evo [status|drafts|rollback <skill>]")
			}
		},
	}
}

func replyEvoStatus(req Request, rt *Runtime, paths evolution.Paths, store *evolution.Store) error {
	mode := "disabled"
	if rt.Config.Evolution.Enabled {
		if m := rt.Config.Evolution.EffectiveMode(); m != "" {
			mode = m
		}
	}
	drafts, err := store.LoadDrafts()
	if err != nil {
		return req.Reply(fmt.Sprintf("Failed to load evolution drafts: %v", err))
	}
	var candidates, quarantined, accepted int
	for _, d := range drafts {
		switch d.Status {
		case evolution.DraftStatusCandidate:
			candidates++
		case evolution.DraftStatusQuarantined:
			quarantined++
		case evolution.DraftStatusAccepted:
			accepted++
		}
	}
	return req.Reply(fmt.Sprintf(
		"Evolution status\nMode: %s\nState dir: %s\nDrafts: %d candidate, %d quarantined, %d accepted",
		mode, paths.RootDir, candidates, quarantined, accepted,
	))
}

func replyEvoDrafts(req Request, store *evolution.Store) error {
	drafts, err := store.LoadDrafts()
	if err != nil {
		return req.Reply(fmt.Sprintf("Failed to load evolution drafts: %v", err))
	}
	var pending []evolution.SkillDraft
	for _, d := range drafts {
		if d.Status == evolution.DraftStatusCandidate || d.Status == evolution.DraftStatusQuarantined {
			pending = append(pending, d)
		}
	}
	if len(pending) == 0 {
		return req.Reply("No candidate or quarantined evolution drafts.")
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Evolution drafts (%d):\n", len(pending))
	for _, d := range pending {
		fmt.Fprintf(&sb, "- [%s] %s -> %s (%s): %s\n", d.Status, d.ID, d.TargetSkillName, d.ChangeKind, d.HumanSummary)
		if len(d.ReviewNotes) > 0 {
			fmt.Fprintf(&sb, "  notes: %s\n", strings.Join(d.ReviewNotes, "; "))
		}
	}
	return req.Reply(strings.TrimRight(sb.String(), "\n"))
}
