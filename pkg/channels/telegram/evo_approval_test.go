package telegram

import (
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/evolution"
)

func TestParseEvoDraftCallback(t *testing.T) {
	id, approve, ok := parseEvoDraftCallback("evo_ok:draft-123")
	if !ok || !approve || id != "draft-123" {
		t.Fatalf("got (%q, %v, %v), want (draft-123, true, true)", id, approve, ok)
	}

	id, approve, ok = parseEvoDraftCallback("evo_no:draft-456")
	if !ok || approve || id != "draft-456" {
		t.Fatalf("got (%q, %v, %v), want (draft-456, false, true)", id, approve, ok)
	}

	for _, bad := range []string{"", "evo_ok:", "evo_no:", "exec_ok:abc", "nav:skills:0"} {
		if _, _, ok := parseEvoDraftCallback(bad); ok {
			t.Fatalf("expected invalid callback data %q to return ok=false", bad)
		}
	}
}

func TestBuildEvoDraftKeyboardAndFormatCard(t *testing.T) {
	kb := buildEvoDraftKeyboard("d-1")
	if len(kb.InlineKeyboard) != 1 || len(kb.InlineKeyboard[0]) != 2 {
		t.Fatalf("expected 1 row with 2 buttons, got %+v", kb.InlineKeyboard)
	}
	if kb.InlineKeyboard[0][0].CallbackData != "evo_ok:d-1" {
		t.Fatalf("unexpected approve callback: %q", kb.InlineKeyboard[0][0].CallbackData)
	}
	if kb.InlineKeyboard[0][1].CallbackData != "evo_no:d-1" {
		t.Fatalf("unexpected reject callback: %q", kb.InlineKeyboard[0][1].CallbackData)
	}

	card := formatEvoDraftCard(evolution.SkillDraft{
		ID:              "d-1",
		TargetSkillName: "weather",
		ChangeKind:      evolution.ChangeKindAppend,
		HumanSummary:    "Use <b>compact</b> table",
		ReviewNotes:     []string{"candidate ok"},
	})
	if !strings.Contains(card, "&lt;b&gt;compact&lt;/b&gt;") {
		t.Fatalf("expected HTML escaping in card summary, got: %s", card)
	}
	if !strings.Contains(card, "weather") || !strings.Contains(card, "d-1") {
		t.Fatalf("expected skill and id in card, got: %s", card)
	}
}
