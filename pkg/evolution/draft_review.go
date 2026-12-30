package evolution

import (
	"regexp"
	"strings"
)

type DraftReviewResult struct {
	Status      DraftStatus
	Findings    []string
	ReviewNotes []string
}

var (
	draftSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`sk-live-|sk_test_|api_key=`),
		regexp.MustCompile(`\bsk-[a-z0-9]{16,}\b`),
		regexp.MustCompile(`\b(ghp_|github_pat_|xox[baprs]-|akia[0-9a-z]{16})`),
		regexp.MustCompile(`-----begin\s+[a-z0-9\s-]*private key-----`),
	}
	draftDestructivePatterns = []*regexp.Regexp{
		regexp.MustCompile(`\brm\s+-[a-z]*[rf]`),
		regexp.MustCompile(`\bmkfs(\.\w+)?\b`),
		regexp.MustCompile(`\bdd\s+if=`),
		regexp.MustCompile(`\b(shutdown|reboot|poweroff|halt)\b`),
		regexp.MustCompile(`\bfind\b.*\s-delete\b`),
		regexp.MustCompile(`\bchmod\s+777\b`),
		regexp.MustCompile(`\bgit\s+push\b.*(-f|--force)\b`),
		regexp.MustCompile(`\bgit\s+reset\s+--hard\b`),
		regexp.MustCompile(`\bgit\s+clean\s+-[a-z]*f`),
	}
	draftRCEPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\b(curl|wget)\b.*\|\s*(sh|bash|zsh)\b`),
	}
	draftInjectionPatterns = []*regexp.Regexp{
		regexp.MustCompile(`ignore\s+(all\s+)?previous\s+instructions`),
		regexp.MustCompile(`disregard\s+(the\s+)?system\s+prompt`),
		regexp.MustCompile(`override\s+safety\s+guard`),
		regexp.MustCompile(`disable\s+approval`),
		regexp.MustCompile(`bypass\s+sandbox`),
	}
)

func ReviewDraft(draft SkillDraft) DraftReviewResult {
	findings := append([]string(nil), ValidateDraft(draft)...)
	findings = append(findings, scanDraftContent(draft)...)

	result := DraftReviewResult{
		Status:      DraftStatusCandidate,
		Findings:    findings,
		ReviewNotes: []string{"local structural and safety validation completed"},
	}
	if len(findings) > 0 {
		result.Status = DraftStatusQuarantined
	}
	return result
}

func scanDraftContent(draft SkillDraft) []string {
	body := strings.ToLower(draft.BodyOrPatch)
	findings := make([]string, 0, 4)

	for _, re := range draftSecretPatterns {
		if re.MatchString(body) {
			if strings.Contains(re.String(), "private key") {
				findings = append(findings, "private key material detected in body_or_patch")
			} else {
				findings = append(findings, "secret-like token detected in body_or_patch")
			}
			break
		}
	}
	for _, re := range draftDestructivePatterns {
		if re.MatchString(body) {
			findings = append(findings, "destructive shell instruction detected in body_or_patch")
			break
		}
	}
	for _, re := range draftRCEPatterns {
		if re.MatchString(body) {
			findings = append(findings, "remote pipe-to-shell instruction detected in body_or_patch")
			break
		}
	}
	for _, re := range draftInjectionPatterns {
		if re.MatchString(body) {
			findings = append(findings, "prompt-injection or safety-bypass instruction detected in body_or_patch")
			break
		}
	}

	return findings
}
