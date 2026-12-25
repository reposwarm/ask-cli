package commands

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/reposwarm/ask-cli/internal/config"
	"github.com/reposwarm/ask-cli/internal/output"
)

var (
	setupProviderFlag    string
	setupRegionFlag      string
	setupAuthFlag        string
	setupModelFlag       string
	setupProxyURLFlag    string
	setupProxyKeyFlag    string
	setupArchHubFlag     string
	setupPortFlag        string
	setupGitHubTokenFlag string
	setupNonInterFlag    bool
	setupSkipDockerFlag  bool
)

// The names setup knows. Its prompts and a reused RepoSwarm config give no others.
var (
	providerNames = []string{"anthropic", "bedrock", "litellm"}
	authMethods   = []string{"iam-role", "access-keys", "profile", "api-keys"}
)

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Set up a local askbox server with Docker",
	Long: `Interactive setup for running askbox locally.

Configures the LLM provider, starts askbox via Docker, and connects the CLI.

If a RepoSwarm installation is detected, its provider settings can be reused.

A second setup offers the saved provider, region and model at their prompts; Enter keeps
them. With --non-interactive or --for-agent, give them again.
It keeps the saved arch-hub (and its GitHub token) unless you give a new one.
--arch-hub "" drops them. It keeps the saved provider key too, if the provider stays the
same (bedrock: also the auth method; litellm: also the proxy URL; a base URL added by
hand: not kept, and its key neither).
It keeps the port of the saved server URL if that is http://localhost:<port> or
http://127.0.0.1:<port>. In place of any other server URL it saves http://localhost:8082,
or your --port. Setup names each setting it drops.

Examples:
  ask setup
  ask setup --provider bedrock --region us-east-1 --model sonnet
  ask setup --provider anthropic --model opus
  ask setup --arch-hub https://github.com/org/arch-hub.git
  ask setup --skip-docker   # Configure only, don't start Docker`,
	RunE: runSetup,
}

func init() {
	setupCmd.Flags().StringVar(&setupProviderFlag, "provider", "", "LLM provider (anthropic, bedrock, litellm)")
	setupCmd.Flags().StringVar(&setupRegionFlag, "region", "", "AWS region (bedrock)")
	setupCmd.Flags().StringVar(&setupAuthFlag, "auth", "", "Auth method (iam-role, access-keys, profile, api-keys)")
	setupCmd.Flags().StringVar(&setupModelFlag, "model", "", "Model alias (sonnet, opus, haiku, fable, sonnet-4.6, opus-4.6) or full model ID")
	setupCmd.Flags().StringVar(&setupProxyURLFlag, "proxy-url", "", "LiteLLM proxy URL")
	setupCmd.Flags().StringVar(&setupProxyKeyFlag, "proxy-key", "", "LiteLLM proxy API key")
	setupCmd.Flags().StringVar(&setupArchHubFlag, "arch-hub", "", "Arch-hub git URL")
	setupCmd.Flags().StringVar(&setupGitHubTokenFlag, "github-token", "", "GitHub token for private arch-hub repos")
	setupCmd.Flags().StringVar(&setupPortFlag, "port", "", "Askbox port (default: the saved local one, else 8082)")
	setupCmd.Flags().BoolVar(&setupNonInterFlag, "non-interactive", false, "Non-interactive mode (requires flags)")
	setupCmd.Flags().BoolVar(&setupSkipDockerFlag, "skip-docker", false, "Configure only, don't start Docker")

	rootCmd.AddCommand(setupCmd)
}

func runSetup(cmd *cobra.Command, args []string) error {
	if err := checkName("--provider", setupProviderFlag, providerNames); err != nil {
		return err
	}
	if err := checkName("--auth", setupAuthFlag, authMethods); err != nil {
		return err
	}

	// File only: setup sets ServerURL itself, so ASK_SERVER_URL is not needed.
	// A config.json that cannot be parsed is an error, before any prompt or
	// write: saving over it would lose the settings it still holds.
	cfg, err := config.LoadFileForEdit()
	if err != nil {
		return err
	}
	// What an earlier setup saved for askbox. This run writes that file anew.
	savedLines, err := config.LoadAskboxEnv()
	if err != nil {
		return err
	}
	saved := savedSetup(savedLines)
	var oldProvider config.ProviderConfig
	if cfg.Provider != nil {
		oldProvider = *cfg.Provider
	}
	reader := bufio.NewReader(os.Stdin)

	provider := setupProviderFlag
	region := setupRegionFlag
	authMethod := setupAuthFlag
	model := setupModelFlag
	proxyURL := setupProxyURLFlag
	proxyKey := setupProxyKeyFlag
	archHub := setupArchHubFlag
	port := setupPortFlag

	// Secrets (only collected during setup, written to env file, NOT saved to config)
	var apiKey, awsKey, awsSecret, awsProfile, bedrockAPIKey string

	// ── Step 1: Auto-detect RepoSwarm config ──
	if provider == "" && !setupNonInterFlag {
		rsVars := config.DetectRepoSwarmConfig()
		if rsVars != nil {
			output.Info("🔍 Detected RepoSwarm configuration!")
			output.Info("")

			// Summarize what we found
			rsProvider := "anthropic"
			if rsVars["CLAUDE_CODE_USE_BEDROCK"] == "1" || rsVars["CLAUDE_PROVIDER"] == "bedrock" {
				rsProvider = "bedrock"
			} else if rsVars["ANTHROPIC_BASE_URL"] != "" {
				rsProvider = "litellm"
			}

			rsModel := rsVars["ANTHROPIC_MODEL"]
			if rsModel == "" {
				rsModel = rsVars["MODEL_ID"]
			}
			rsRegion := rsVars["AWS_REGION"]
			if rsRegion == "" {
				rsRegion = rsVars["AWS_DEFAULT_REGION"]
			}

			output.Info(fmt.Sprintf("  Provider: %s", rsProvider))
			if rsRegion != "" {
				output.Info(fmt.Sprintf("  Region:   %s", rsRegion))
			}
			if rsModel != "" {
				output.Info(fmt.Sprintf("  Model:    %s", rsModel))
			}
			output.Info("")

			reuse := promptYesNo(reader, "Reuse these settings?", true)
			if reuse {
				provider = rsProvider
				if rsRegion != "" {
					region = rsRegion
				}
				if rsModel != "" {
					model = rsModel
				}
				// Carry forward all env vars for the env file
				if rsVars["ANTHROPIC_API_KEY"] != "" {
					apiKey = rsVars["ANTHROPIC_API_KEY"]
				}
				if rsVars["AWS_ACCESS_KEY_ID"] != "" {
					awsKey = rsVars["AWS_ACCESS_KEY_ID"]
				}
				if rsVars["AWS_SECRET_ACCESS_KEY"] != "" {
					awsSecret = rsVars["AWS_SECRET_ACCESS_KEY"]
				}
				if rsVars["AWS_PROFILE"] != "" {
					awsProfile = rsVars["AWS_PROFILE"]
				}
				if rsVars["ANTHROPIC_BASE_URL"] != "" {
					proxyURL = rsVars["ANTHROPIC_BASE_URL"]
				}
				if rsVars["LITELLM_API_KEY"] != "" {
					proxyKey = rsVars["LITELLM_API_KEY"]
				}

				// Detect auth method from env vars
				if provider == "bedrock" {
					if awsKey != "" {
						authMethod = "access-keys"
					} else if awsProfile != "" {
						authMethod = "profile"
					} else if rsVars["AWS_BEARER_TOKEN_BEDROCK"] != "" {
						authMethod = "api-keys"
						bedrockAPIKey = rsVars["AWS_BEARER_TOKEN_BEDROCK"]
					} else {
						authMethod = "iam-role"
					}
				}
			}
		}
	}

	// ── Step 2: Interactive provider setup ──
	if provider == "" && !setupNonInterFlag && !output.AgentMode {
		output.Info("")
		output.Info("⚙️  Askbox Provider Setup")
		output.Info("")
		output.Info("  Which LLM provider should askbox use?")
		output.Info("")
		output.Info("  1) anthropic  — Direct Anthropic API (API key)")
		output.Info("  2) bedrock    — Amazon Bedrock (AWS credentials)")
		output.Info("  3) litellm    — LiteLLM proxy (custom endpoint)")
		output.Info("")

		label, defaultProvider := "Provider [1/2/3]", "anthropic"
		if savedProvider := saved.provider(oldProvider); savedProvider != "" {
			label, defaultProvider = fmt.Sprintf("%s (Enter keeps %s)", label, savedProvider), savedProvider
		}
		provider = promptChoice(reader, label, map[string]string{
			"1": "anthropic", "2": "bedrock", "3": "litellm",
			"anthropic": "anthropic", "bedrock": "bedrock", "litellm": "litellm",
		}, defaultProvider)
	}

	if provider == "" {
		return fmt.Errorf("--provider is required in non-interactive mode")
	}

	savedAuth := ""
	if oldProvider.Name == provider && slices.Contains(authMethods, oldProvider.AuthMethod) {
		savedAuth = oldProvider.AuthMethod
	}
	savedProxyURL := ""
	if saved.value("CLAUDE_PROVIDER") == provider {
		savedProxyURL = saved.value("ANTHROPIC_BASE_URL")
	}

	// Provider-specific prompts
	if !setupNonInterFlag && !output.AgentMode {
		switch provider {
		case "bedrock":
			if region == "" {
				region = promptString(reader, "AWS Region", valueOrDefault(saved.region(oldProvider), "us-east-1"))
			}
			if authMethod == "" {
				output.Info("")
				output.Info("  How should askbox authenticate with AWS?")
				output.Info("")
				output.Info("  1) iam-role     — EC2/ECS instance role (recommended)")
				output.Info("  2) access-keys  — AWS access key + secret")
				output.Info("  3) profile      — Named AWS profile")
				output.Info("  4) api-keys     — Bedrock API keys")
				output.Info("")

				label, defaultAuth := "Auth method [1/2/3/4]", "iam-role"
				if savedAuth != "" {
					label, defaultAuth = fmt.Sprintf("Auth method [1/2/3/4] (Enter keeps %s)", savedAuth), savedAuth
				}
				authMethod = promptChoice(reader, label, map[string]string{
					"1": "iam-role", "2": "access-keys", "3": "profile", "4": "api-keys",
					"iam-role": "iam-role", "access-keys": "access-keys", "profile": "profile", "api-keys": "api-keys",
				}, defaultAuth)
			}

			hasSavedKey := len(saved.keptKey(provider, authMethod, "")) > 0
			switch authMethod {
			case "access-keys":
				if awsKey == "" {
					awsKey = promptString(reader, keepLabel("AWS Access Key ID", hasSavedKey), "")
				}
				keepPair := awsKey == "" && hasSavedKey
				if awsSecret == "" && !keepPair {
					awsSecret = promptString(reader, "AWS Secret Access Key", "")
				}
			case "profile":
				if awsProfile == "" {
					defaultProfile := "default"
					if hasSavedKey {
						defaultProfile = ""
					}
					awsProfile = promptString(reader, keepLabel("AWS Profile name", hasSavedKey), defaultProfile)
				}
			case "api-keys":
				if bedrockAPIKey == "" {
					bedrockAPIKey = promptString(reader, keepLabel("Bedrock API Key", hasSavedKey), "")
				}
			}

		case "anthropic":
			if apiKey == "" {
				apiKey = promptString(reader, keepLabel("Anthropic API Key", len(saved.keptKey(provider, "", "")) > 0), "")
			}

		case "litellm":
			if proxyURL == "" {
				if savedProxyURL != "" {
					proxyURL = promptString(reader, keepLabel("LiteLLM proxy URL", true), "")
				} else {
					proxyURL = promptString(reader, "LiteLLM proxy URL", "http://localhost:4000")
				}
			}
			if proxyKey == "" {
				label := "LiteLLM API key (blank if none)"
				if len(saved.keptKey(provider, "", valueOrDefault(proxyURL, savedProxyURL))) > 0 {
					label = keepLabel("LiteLLM API key", true)
				}
				proxyKey = promptString(reader, label, "")
			}
		}

		if model == "" {
			output.Info("")
			output.Info("  Model aliases: " + strings.Join(config.AliasNames(), ", "))
			model = promptString(reader, "Model", valueOrDefault(saved.model(oldProvider, provider), config.DefaultModelAlias))
		}
	}

	// With no new one given, the saved key still needs its auth method or proxy.
	if provider == "bedrock" && authMethod == "" {
		authMethod = savedAuth
	}
	proxyKept := provider == "litellm" && proxyURL == "" && savedProxyURL != ""
	if proxyKept {
		proxyURL = savedProxyURL
	}

	if model != "" && config.IsRetiredModel(config.ResolveModelAlias(provider, model)) {
		output.Warning(fmt.Sprintf("model %q is retired and askbox will fail with it; use an alias (%s) or a current ID", model, strings.Join(config.AliasNames(), ", ")))
	}

	// ── Step 3: Arch-hub URL ──
	savedHub := saved.keptHub(cfg)
	if cmd.Flags().Changed("arch-hub") {
		savedHub = "" // --arch-hub "" asks for no hub
	}
	if archHub == "" && !setupNonInterFlag && !output.AgentMode {
		output.Info("")
		label := "Arch-hub git URL (blank to skip)"
		if savedHub != "" {
			label = keepLabel("Arch-hub git URL", true)
		}
		archHub = promptString(reader, label, "")
	}
	hubKept := archHub == "" && savedHub != ""
	if hubKept {
		archHub = savedHub
		output.Success("Kept the saved arch-hub (no new one given)")
	}

	// ── Step 4: Save config ──
	var oldHub string
	if cfg.ArchHub != nil {
		oldHub = cfg.ArchHub.URL
	}
	// A kept URL may hold a login. If config.json does not have it yet, it stays out.
	configHub, configProxyURL := archHub, proxyURL
	if hubKept && archHub != oldHub {
		configHub = ""
		warnSaved("ARCH_HUB_URL stays in askbox.env only, config.json names no arch-hub")
	}
	if proxyKept && proxyURL != oldProvider.ProxyURL {
		configProxyURL = ""
		warnSaved("ANTHROPIC_BASE_URL stays in askbox.env only, config.json names no proxy URL")
	}
	cfg.Provider = &config.ProviderConfig{
		Name:       provider,
		Region:     region,
		AuthMethod: authMethod,
		Model:      model,
		ProxyURL:   configProxyURL,
	}
	if archHub == "" && oldHub != "" && !cmd.Flags().Changed("arch-hub") {
		warnSaved("The arch-hub is dropped from config.json too: setup cannot tell if askbox.env has another one. Set it with --arch-hub.")
	}
	if configHub == "" {
		cfg.ArchHub = nil
	} else if configHub != oldHub {
		cfg.ArchHub = &config.ArchHubConfig{URL: configHub}
	}
	savedPort := localPort(cfg.ServerURL)
	if port == "" && savedPort != "" && savedPort != defaultPort {
		output.Success(fmt.Sprintf("Kept the saved port %s (no --port given)", savedPort))
	}
	port = valueOrDefault(port, valueOrDefault(savedPort, defaultPort))
	if savedPort == "" {
		warnSaved(fmt.Sprintf("The saved serverUrl is replaced by http://localhost:%s: setup cannot tell that it is a local askbox", port))
	}
	cfg.ServerURL = fmt.Sprintf("http://localhost:%s", port)

	if err := config.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	output.Success(fmt.Sprintf("Config saved to %s", config.Path()))

	// ── Step 5: Write env file and docker-compose ──
	dataDir := config.DataDir()
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	// Write askbox.env (secrets go here, NOT in config.json)
	envVars := buildEnvVars(provider, region, authMethod, model, apiKey, awsKey, awsSecret, awsProfile, bedrockAPIKey, proxyURL, proxyKey, archHub)

	if kept := saved.addKey(envVars, saved.keptKey(provider, authMethod, proxyURL)); len(kept) > 0 {
		output.Success(fmt.Sprintf("Kept the saved %s (same provider, no new one given)", strings.Join(kept, " and ")))
	}

	// Ensure GITHUB_TOKEN is set for private GitHub arch-hub repos
	onGitHub := strings.Contains(archHub, "github.com")
	savedToken := saved.keptToken(archHub)
	if (onGitHub || savedToken != "") && envVars["GITHUB_TOKEN"] == "" {
		// buildEnvVars has looked everywhere else.
		ghToken := ""
		if onGitHub {
			ghToken = os.Getenv("GH_TOKEN")
		}
		if ghToken == "" && !setupNonInterFlag && !output.AgentMode {
			label := keepLabel("GitHub Token", true)
			if savedToken == "" {
				output.Warning("Your arch-hub appears to be on GitHub but no GITHUB_TOKEN was found.")
				output.Info("  Private repos need a token for cloning.")
				label = "GitHub Token (blank to skip)"
			}
			ghToken = promptString(reader, label, "")
		} else if ghToken == "" && savedToken == "" {
			output.Warning("No GITHUB_TOKEN found — private arch-hub repos will fail to clone.")
			output.Info("  Set it with: echo 'GITHUB_TOKEN=ghp_xxx' >> " + filepath.Join(dataDir, "askbox.env"))
		}
		if ghToken == "" && savedToken != "" {
			ghToken = savedToken
			output.Success("Kept the saved GITHUB_TOKEN (arch-hub not changed)")
		}
		if ghToken != "" {
			envVars["GITHUB_TOKEN"] = ghToken
		}
	}

	dropped := saved.dropped(envVars)
	saved.restoreLines(envVars)
	envPath := filepath.Join(dataDir, "askbox.env")
	if err := writeEnvFile(envPath, envVars); err != nil {
		return fmt.Errorf("write env file: %w", err)
	}
	output.Success(fmt.Sprintf("Env file written to %s", envPath))
	if len(dropped) > 0 {
		warnSaved("Not kept from the old askbox.env: " + strings.Join(dropped, ", "))
	}

	// Write docker-compose.yml
	composePath := filepath.Join(dataDir, "docker-compose.yml")
	if err := writeComposeFile(composePath, port, archHub, dataDir); err != nil {
		return fmt.Errorf("write compose file: %w", err)
	}
	output.Success(fmt.Sprintf("Docker compose written to %s", composePath))

	// ── Step 6: Start Docker (optional) ──
	if setupSkipDockerFlag {
		output.Info("")
		output.Info("Skipping Docker startup. To start manually:")
		output.Info(fmt.Sprintf("  cd %s && docker compose up -d", dataDir))
		return nil
	}

	if !checkDocker() {
		output.Info("")
		output.Info("⚠️  Docker not found. To start askbox manually:")
		output.Info(fmt.Sprintf("  cd %s && docker compose up -d", dataDir))
		return nil
	}

	output.Info("")
	output.Info("🐳 Starting askbox...")

	startCmd := exec.Command("docker", "compose", "up", "-d")
	startCmd.Dir = dataDir
	startCmd.Stdout = os.Stdout
	startCmd.Stderr = os.Stderr
	if err := startCmd.Run(); err != nil {
		output.Error("Failed to start askbox", fmt.Sprintf("Run manually: cd %s && docker compose up -d", dataDir))
		return err
	}

	output.Info("")
	output.Success("Askbox is running!")
	output.Info("")
	output.Info("  Check status:  ask status")
	output.Info("  Ask something: ask \"how does auth work?\"")
	if archHub == "" {
		output.Info("")
		output.Info("  💡 No arch-hub configured. Load one with:")
		output.Info("     ask refresh --url https://github.com/org/arch-hub.git")
	}
	return nil
}

// checkName returns an error if value is given and is not one of names.
func checkName(flag, value string, names []string) error {
	if value == "" || slices.Contains(names, value) {
		return nil
	}
	return fmt.Errorf("unknown %s %q (valid: %s)", flag, value, strings.Join(names, ", "))
}

// buildEnvVars creates the environment variables for the askbox container.
func buildEnvVars(provider, region, authMethod, model, apiKey, awsKey, awsSecret, awsProfile, bedrockAPIKey, proxyURL, proxyKey, archHub string) map[string]string {
	vars := map[string]string{}

	switch provider {
	case "bedrock":
		vars["CLAUDE_CODE_USE_BEDROCK"] = "1"
		vars["CLAUDE_PROVIDER"] = "bedrock"
		if region != "" {
			vars["AWS_REGION"] = region
		}
		switch authMethod {
		case "access-keys":
			if awsKey != "" {
				vars["AWS_ACCESS_KEY_ID"] = awsKey
			}
			if awsSecret != "" {
				vars["AWS_SECRET_ACCESS_KEY"] = awsSecret
			}
		case "profile":
			if awsProfile != "" {
				vars["AWS_PROFILE"] = awsProfile
			}
		case "api-keys":
			if bedrockAPIKey != "" {
				vars["AWS_BEARER_TOKEN_BEDROCK"] = bedrockAPIKey
			}
		}

	case "anthropic":
		vars["CLAUDE_PROVIDER"] = "anthropic"
		if apiKey != "" {
			vars["ANTHROPIC_API_KEY"] = apiKey
		}

	case "litellm":
		vars["CLAUDE_PROVIDER"] = "litellm"
		if proxyURL != "" {
			vars["ANTHROPIC_BASE_URL"] = proxyURL
		}
		if proxyKey != "" {
			vars["LITELLM_API_KEY"] = proxyKey
		}
	}

	if model != "" {
		// Resolve alias to full model ID
		resolved := config.ResolveModelAlias(provider, model)
		vars["ANTHROPIC_MODEL"] = resolved
	}
	if archHub != "" {
		vars["ARCH_HUB_URL"] = archHub
	}

	// Include GITHUB_TOKEN for private arch-hub repos
	// Priority: --github-token flag > env > RepoSwarm worker.env
	ghToken := setupGitHubTokenFlag
	if ghToken == "" {
		ghToken = os.Getenv("GITHUB_TOKEN")
	}
	if ghToken == "" {
		rsVars := config.DetectRepoSwarmConfig()
		if rsVars != nil {
			ghToken = rsVars["GITHUB_TOKEN"]
		}
	}
	if ghToken != "" {
		vars["GITHUB_TOKEN"] = ghToken
	}

	return vars
}

func writeEnvFile(path string, vars map[string]string) error {
	var lines []string
	// Write in deterministic order
	keyOrder := []string{
		"CLAUDE_PROVIDER", "CLAUDE_CODE_USE_BEDROCK",
		"AWS_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_PROFILE", "AWS_BEARER_TOKEN_BEDROCK",
		"ANTHROPIC_API_KEY", "ANTHROPIC_MODEL", "ANTHROPIC_BASE_URL",
		"LITELLM_API_KEY", "ARCH_HUB_URL", "GITHUB_TOKEN",
	}
	for _, k := range keyOrder {
		if v, ok := vars[k]; ok {
			lines = append(lines, fmt.Sprintf("%s=%s", k, v))
		}
	}
	// Any remaining keys
	for k, v := range vars {
		found := false
		for _, kk := range keyOrder {
			if k == kk {
				found = true
				break
			}
		}
		if !found {
			lines = append(lines, fmt.Sprintf("%s=%s", k, v))
		}
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0600) // 0600 for secrets
}

func writeComposeFile(path, port, archHub, dataDir string) error {
	compose := fmt.Sprintf(`services:
  askbox:
    container_name: askbox
    image: ghcr.io/reposwarm/askbox:latest
    network_mode: host
    env_file:
      - askbox.env
    environment:
      - ASKBOX_PORT=%s
    volumes:
      - %s/arch-hub:/tmp/arch-hub
    healthcheck:
      test: ["CMD", "python3", "-c", "import urllib.request; urllib.request.urlopen('http://localhost:%s/health')"]
      interval: 10s
      timeout: 5s
      retries: 5
    restart: unless-stopped
`, port, dataDir, port)

	// Ensure arch-hub directory exists
	os.MkdirAll(filepath.Join(dataDir, "arch-hub"), 0755)

	return os.WriteFile(path, []byte(compose), 0644)
}

func checkDocker() bool {
	cmd := exec.Command("docker", "info")
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run() == nil
}

// ── Interactive prompts ──

// keepLabel tells the user that Enter keeps a saved value, without showing it.
func keepLabel(label string, hasSaved bool) string {
	if hasSaved {
		label += " (Enter keeps the saved one)"
	}
	return label
}

func promptString(reader *bufio.Reader, label, defaultVal string) string {
	if output.AgentMode {
		return defaultVal
	}
	if defaultVal != "" {
		fmt.Printf("  %s [%s]: ", label, defaultVal)
	} else {
		fmt.Printf("  %s: ", label)
	}
	line, _ := reader.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return defaultVal
	}
	return line
}

func promptChoice(reader *bufio.Reader, label string, choices map[string]string, defaultVal string) string {
	if output.AgentMode {
		return defaultVal
	}
	for {
		fmt.Printf("  %s: ", label)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			return defaultVal
		}
		if val, ok := choices[strings.ToLower(line)]; ok {
			return val
		}
		fmt.Println("  Invalid choice, try again.")
	}
}

func promptYesNo(reader *bufio.Reader, label string, defaultYes bool) bool {
	if output.AgentMode {
		return defaultYes
	}
	def := "Y/n"
	if !defaultYes {
		def = "y/N"
	}
	fmt.Printf("  %s [%s]: ", label, def)
	line, _ := reader.ReadString('\n')
	line = strings.TrimSpace(strings.ToLower(line))
	if line == "" {
		return defaultYes
	}
	return line == "y" || line == "yes"
}
