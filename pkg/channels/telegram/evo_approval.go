package telegram

import (
	"context"
	"fmt"
	"html"
	"path/filepath"
	"strings"

	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/evolution"
)

const (
	evoCallbackApprovePrefix = "evo_ok:"
	evoCallbackRejectPrefix  = "evo_no:"
)

func parseEvoDraftCallback(data string) (draftID string, approve bool, ok bool) {
	if strings.HasPrefix(data, evoCallbackApprovePrefix) {
		id := strings.TrimPrefix(data, evoCallbackApprovePrefix)
		return id, true, id != ""
	}
	if strings.HasPrefix(data, evoCallbackRejectPrefix) {
		id := strings.TrimPrefix(data, evoCallbackRejectPrefix)
		return id, false, id != ""
	}
	return "", false, false
}

func buildEvoDraftKeyboard(draftID string) *telego.InlineKeyboardMarkup {
	return tu.InlineKeyboard(
		tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("✅ Approve & Apply").WithCallbackData(evoCallbackApprovePrefix+draftID),
			tu.InlineKeyboardButton("❌ Reject").WithCallbackData(evoCallbackRejectPrefix+draftID),
		),
	)
}

func formatEvoDraftCard(draft evolution.SkillDraft) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "🧬 <b>Evolution Draft</b> · <code>%s</code>\n", html.EscapeString(draft.ID))
	fmt.Fprintf(&sb, "<b>Skill:</b> <code>%s</code> (%s)\n", html.EscapeString(draft.TargetSkillName), html.EscapeString(string(draft.ChangeKind)))
	if strings.TrimSpace(draft.HumanSummary) != "" {
		fmt.Fprintf(&sb, "<b>Summary:</b> %s\n", html.EscapeString(draft.HumanSummary))
	}
	if len(draft.ReviewNotes) > 0 {
		fmt.Fprintf(&sb, "<b>Notes:</b> %s\n", html.EscapeString(strings.Join(draft.ReviewNotes, "; ")))
	}
	sb.WriteString("\n<i>Only allowed senders can approve or reject.</i>")
	return sb.String()
}

// SendEvoDraftCard sends an HTML inline Approve/Reject card for a candidate
// evolution draft to the given Telegram chat.
func (c *TelegramChannel) SendEvoDraftCard(ctx context.Context, chatIDStr string, draft evolution.SkillDraft) error {
	if c == nil || c.bot == nil {
		return fmt.Errorf("telegram bot is not initialized")
	}
	chatID, threadID, err := parseTelegramChatID(chatIDStr)
	if err != nil {
		return fmt.Errorf("invalid telegram chat id for evolution card: %w", err)
	}
	params := tu.Message(tu.ID(chatID), formatEvoDraftCard(draft)).
		WithParseMode(telego.ModeHTML).
		WithReplyMarkup(buildEvoDraftKeyboard(draft.ID))
	if threadID != 0 {
		params.MessageThreadID = threadID
	}
	_, err = c.bot.SendMessage(ctx, params)
	return err
}

func (c *TelegramChannel) resolveEvoPaths() (workspace string, paths evolution.Paths) {
	ws := c.evoWorkspace
	if strings.TrimSpace(ws) == "" {
		ws = filepath.Join(config.GetHome(), "workspace")
	}
	return ws, evolution.NewPaths(ws, c.evoStateDir)
}

// SetEvolutionPaths configures the workspace and optional state_dir used when
// resolving inline Approve/Reject callbacks for evolution drafts.
func (c *TelegramChannel) SetEvolutionPaths(workspace, stateDir string) {
	c.evoWorkspace = strings.TrimSpace(workspace)
	c.evoStateDir = strings.TrimSpace(stateDir)
}

func (c *TelegramChannel) handleEvoDraftCallback(ctx context.Context, query telego.CallbackQuery) error {
	draftID, approve, ok := parseEvoDraftCallback(query.Data)
	if !ok {
		return nil
	}
	senderID := fmt.Sprintf("%d", query.From.ID)
	if !c.IsAllowed(senderID) {
		_ = c.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            "Unauthorized",
		})
		return nil
	}

	ws, paths := c.resolveEvoPaths()
	var (
		draft  evolution.SkillDraft
		err    error
		status string
		toast  string
	)
	if approve {
		draft, err = evolution.ApproveAndApplyDraft(ctx, ws, paths, draftID)
		status = "✅ Approved & Applied"
		toast = "Draft applied"
	} else {
		draft, err = evolution.RejectDraft(paths, draftID)
		status = "❌ Rejected"
		toast = "Draft rejected"
	}
	if err != nil {
		status = "⚠️ Failed: " + err.Error()
		toast = err.Error()
	}

	_ = c.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
		Text:            toast,
	})
	if msg := query.Message; msg != nil {
		chatID := msg.GetChat().ID
		msgID := msg.GetMessageID()
		var base string
		if draft.ID != "" {
			base = formatEvoDraftCard(draft)
		} else {
			base = fmt.Sprintf("🧬 <b>Evolution Draft</b> · <code>%s</code>", html.EscapeString(draftID))
		}
		_, _ = c.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:    tu.ID(chatID),
			MessageID: msgID,
			Text:      fmt.Sprintf("%s\n\n<b>Decision:</b> %s", base, html.EscapeString(status)),
			ParseMode: telego.ModeHTML,
		})
	}
	return nil
}
