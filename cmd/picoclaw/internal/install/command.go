package install

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/sipeed/picoclaw/cmd/picoclaw/internal"
	"github.com/sipeed/picoclaw/pkg/config"
)

// NewInstallCommand returns the `install` subcommand that installs the binary
// into ~/.local/bin/<binaryName>, optionally runs a guided setup wizard when
// config.json is missing, and registers a systemd --user gateway service.
func NewInstallCommand(binaryName string) *cobra.Command {
	var (
		binDir    string
		noSystemd bool
		noWizard  bool
	)

	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install binary, run initial config wizard if needed, and enable systemd --user service",
		RunE: func(cmd *cobra.Command, _ []string) error {
			homeDir, err := os.UserHomeDir()
			if err != nil {
				return fmt.Errorf("failed to determine user home directory: %w", err)
			}
			if strings.TrimSpace(binDir) == "" {
				binDir = filepath.Join(homeDir, ".local", "bin")
			}

			exePath, err := os.Executable()
			if err != nil {
				return fmt.Errorf("failed to resolve current binary path: %w", err)
			}
			if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
				exePath = resolved
			}

			targetPath := filepath.Join(binDir, binaryName)
			if err := installBinaryAtomic(exePath, targetPath); err != nil {
				return err
			}
			fmt.Printf("Installed binary: %s\n", targetPath)

			appHome := config.GetHome()
			configPath := internal.GetConfigPath()
			if _, statErr := os.Stat(configPath); os.IsNotExist(statErr) && !noWizard {
				fmt.Printf("\nNo config found at %s. Starting guided setup wizard...\n\n", configPath)
				if err := runSetupWizard(os.Stdin, os.Stdout, appHome, configPath); err != nil {
					return err
				}
			} else if statErr == nil {
				fmt.Printf("Existing config kept: %s\n", configPath)
			}

			if err := os.MkdirAll(filepath.Join(appHome, "workspace"), 0o755); err != nil {
				return fmt.Errorf("failed to create workspace dir: %w", err)
			}

			if noSystemd {
				fmt.Println("Skipped systemd --user service setup (--no-systemd).")
				return nil
			}

			serviceName := binaryName + "-gateway.service"
			unitPath, err := writeSystemdUserUnit(homeDir, serviceName, targetPath, appHome)
			if err != nil {
				return err
			}
			fmt.Printf("Wrote systemd user unit: %s\n", unitPath)

			if err := enableSystemdUserUnit(serviceName); err != nil {
				fmt.Printf("Warning: could not enable systemd --user service automatically: %v\n", err)
				fmt.Printf("Run manually:\n  systemctl --user daemon-reload\n  systemctl --user enable --now %s\n", serviceName)
			} else {
				fmt.Printf("Enabled and started: %s\n", serviceName)
			}
			fmt.Println("Tip (VM): run `loginctl enable-linger $USER` so the bot stays running after SSH logout.")
			return nil
		},
	}

	cmd.Flags().StringVar(&binDir, "bin-dir", "", "Install directory for the binary (default: ~/.local/bin)")
	cmd.Flags().BoolVar(&noSystemd, "no-systemd", false, "Skip creating and enabling the systemd --user service")
	cmd.Flags().BoolVar(&noWizard, "no-wizard", false, "Skip interactive setup wizard when config.json is missing")
	return cmd
}

func installBinaryAtomic(src, dst string) error {
	cleanSrc := filepath.Clean(src)
	cleanDst := filepath.Clean(dst)
	if cleanSrc == cleanDst {
		return os.Chmod(cleanDst, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(cleanDst), 0o755); err != nil {
		return fmt.Errorf("failed to create bin dir %s: %w", filepath.Dir(cleanDst), err)
	}
	tmp := cleanDst + ".new"
	in, err := os.Open(cleanSrc)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, cleanDst)
}

func writeSystemdUserUnit(homeDir, serviceName, binaryPath, appHome string) (string, error) {
	unitDir := filepath.Join(homeDir, ".config", "systemd", "user")
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create systemd user dir: %w", err)
	}
	unitPath := filepath.Join(unitDir, serviceName)
	content := fmt.Sprintf(`[Unit]
Description=%s Gateway
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s gateway
Environment=PICOCLAW_HOME=%s
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
`, strings.TrimSuffix(serviceName, "-gateway.service"), binaryPath, appHome)
	if err := os.WriteFile(unitPath, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("failed to write systemd unit: %w", err)
	}
	return unitPath, nil
}

func enableSystemdUserUnit(serviceName string) error {
	for _, args := range [][]string{
		{"--user", "daemon-reload"},
		{"--user", "enable", "--now", serviceName},
	} {
		cmd := exec.Command("systemctl", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s: %v (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func runSetupWizard(in io.Reader, out io.Writer, appHome, configPath string) error {
	reader := bufio.NewReader(in)

	apiBase := promptLine(reader, out, "1/6 API endpoint (OpenAI-compatible, e.g. https://api.openai.com/v1): ")
	apiBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if apiBase == "" {
		return fmt.Errorf("API endpoint is required")
	}

	apiKey := promptSecret(reader, out, "2/6 API key (hidden): ")
	if apiKey == "" {
		return fmt.Errorf("API key is required")
	}

	modelID := chooseModel(reader, out, apiBase, apiKey)
	if modelID == "" {
		return fmt.Errorf("model name is required")
	}

	tgToken := promptSecret(reader, out, "4/6 Telegram bot token (hidden, optional - enter to skip): ")
	var allowFrom []string
	if tgToken != "" {
		rawAllow := promptLine(reader, out, "    Allowed Telegram user IDs (comma-separated, strongly recommended): ")
		allowFrom = splitCleanCSV(rawAllow)
		if len(allowFrom) == 0 {
			fmt.Fprintln(out, "    WARNING: allow_from is empty — bot will accept messages from ANY Telegram user!")
		}
	}

	rawWhitelist := promptLine(reader, out, "5/6 Extra whitelisted folders (comma-separated, default empty): ")
	var whitelistPatterns []string
	for _, p := range splitCleanCSV(rawWhitelist) {
		clean := strings.TrimRight(filepath.Clean(p), "/")
		if clean == "" || clean == "." {
			continue
		}
		whitelistPatterns = append(whitelistPatterns, "^"+regexp.QuoteMeta(clean)+"(/|$)")
	}

	optRaw := strings.ToLower(strings.TrimSpace(promptLine(reader, out, "6/6 Enable token-saving optimization preset? [Y/n]: ")))
	enableOpt := optRaw == "" || optRaw == "y" || optRaw == "yes"

	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = filepath.Join(appHome, "workspace")
	cfg.Agents.Defaults.RestrictToWorkspace = true
	cfg.Agents.Defaults.ModelName = modelID
	cfg.ModelList = []*config.ModelConfig{
		{
			ModelName: modelID,
			Model:     "openai/" + modelID,
			APIKeys:   config.SecureStrings{config.NewSecureString(apiKey)},
			APIBase:   apiBase,
		},
	}

	// Safe defaults regardless of optimization preset.
	cfg.Tools.Cron.AllowCommand = false
	cfg.Tools.Exec.UnknownCommandPolicy = "ask"
	if len(whitelistPatterns) > 0 {
		cfg.Tools.AllowReadPaths = whitelistPatterns
		cfg.Tools.AllowWritePaths = whitelistPatterns
	}

	if enableOpt {
		cfg.Agents.Defaults.ContextManager = "notebook"
		cfg.Agents.Defaults.ContextWindow = 65536
		cfg.Agents.Defaults.SummarizeTokenPercent = 60
		cfg.Agents.Defaults.SummarizeMessageThreshold = 16
		cfg.Tools.LazyLoading.Enabled = true
		cfg.Tools.Exec.MaxOutputChars = 8000
		cfg.Tools.ReadFile.MaxLines = 250
		cfg.Gateway.LogLevel = "warn"
	}

	if tgToken != "" {
		rawSettings, _ := json.Marshal(map[string]any{"token": tgToken})
		tg := &config.Channel{
			Enabled:   true,
			Type:      config.ChannelTelegram,
			AllowFrom: config.FlexibleStringSlice(allowFrom),
			Settings:  config.RawNode(rawSettings),
		}
		cfg.Channels[config.ChannelTelegram] = tg
	}

	if err := os.MkdirAll(appHome, 0o700); err != nil {
		return fmt.Errorf("failed to create home dir %s: %w", appHome, err)
	}
	if err := config.SaveConfig(configPath, cfg); err != nil {
		return fmt.Errorf("failed to save config %s: %w", configPath, err)
	}
	_ = os.Chmod(configPath, 0o600)
	fmt.Fprintf(out, "\nSaved config (0600): %s\n", configPath)
	return nil
}

func promptLine(reader *bufio.Reader, out io.Writer, label string) string {
	fmt.Fprint(out, label)
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line)
}

func promptSecret(reader *bufio.Reader, out io.Writer, label string) string {
	fmt.Fprint(out, label)
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(out)
		if err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line)
}

func chooseModel(reader *bufio.Reader, out io.Writer, apiBase, apiKey string) string {
	models := fetchOpenAIModels(apiBase, apiKey)
	if len(models) > 0 {
		fmt.Fprintf(out, "3/6 Found %d model(s):\n", len(models))
		for i, m := range models {
			fmt.Fprintf(out, "    [%d] %s\n", i+1, m)
		}
		choice := promptLine(reader, out, "    Choose model number (or type model ID) [1]: ")
		if choice == "" {
			return models[0]
		}
		if idx, err := strconv.Atoi(choice); err == nil && idx >= 1 && idx <= len(models) {
			return models[idx-1]
		}
		return choice
	}
	return promptLine(reader, out, "3/6 Model ID (could not auto-fetch /models): ")
}

func fetchOpenAIModels(apiBase, apiKey string) []string {
	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(apiBase, "/")+"/models", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return nil
	}
	defer resp.Body.Close()

	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil
	}
	out := make([]string, 0, len(payload.Data))
	for _, m := range payload.Data {
		if id := strings.TrimSpace(m.ID); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func splitCleanCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}
