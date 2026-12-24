package commands

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Set up a local askbox server with Docker",
	Long: `Interactive setup for running askbox locally.

Configures the LLM provider, starts askbox via Docker, and connects the CLI.

If a RepoSwarm installation is detected, its provider settings can be reused.

A second setup keeps the saved arch-hub (and its GitHub token) unless you give a new one.
--arch-hub "" drops them. It keeps the saved provider key too, if the provider stays the
same (bedrock: also the auth method; litellm: also the proxy URL).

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
	setupCmd.Flags().StringVar(&setupPortFlag, "port", "8082", "Askbox port")
	setupCmd.Flags().BoolVar(&setupNonInterFlag, "non-interactive", false, "Non-interactive mode (requires flags)")
	setupCmd.Flags().BoolVar(&setupSkipDockerFlag, "skip-docker", false, "Configure only, don't start Docker")

	rootCmd.AddCommand(setupCmd)
}

func runSetup(cmd *cobra.Command, args []string) error {
	// File only: setup sets ServerURL itself, so ASK_SERVER_URL is not needed.
	// A config.json that cannot be parsed is an error, before any prompt or
	// write: saving over it would lose the settings it still holds.
	cfg, err := config.LoadFileForEdit()
	if err != nil {
		return err
	}
	// What an earlier setup saved for askbox. This run writes that file anew.
	savedEnv, err := config.LoadAskboxEnv()
	if err != nil {
		return err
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

		provider = promptChoice(reader, "Provider [1/2/3]", map[string]string{
			"1": "anthropic", "2": "bedrock", "3": "litellm",
			"anthropic": "anthropic", "bedrock": "bedrock", "litellm": "litellm",
		}, "anthropic")
	}

	if provider == "" {
		return fmt.Errorf("--provider is required in non-interactive mode")
	}

	// The saved keys may be used again only with the provider they were saved for.
	var savedKeys map[string]string
	if config.EnvValue(savedEnv["CLAUDE_PROVIDER"]) == provider {
		savedKeys = savedEnv
	}
	savedAuth := ""
	if cfg.Provider != nil && cfg.Provider.Name == provider {
		savedAuth = cfg.Provider.AuthMethod
	}
	savedProxyURL := config.EnvValue(savedKeys["ANTHROPIC_BASE_URL"])

	// Provider-specific prompts
	if !setupNonInterFlag && !output.AgentMode {
		switch provider {
		case "bedrock":
			if region == "" {
				region = promptString(reader, "AWS Region", "us-east-1")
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

			switch authMethod {
			case "access-keys":
				savedID := config.EnvValue(savedKeys["AWS_ACCESS_KEY_ID"])
				if config.EnvValue(savedKeys["AWS_SECRET_ACCESS_KEY"]) == "" {
					savedID = "" // of no use without its secret
				}
				if awsKey == "" {
					awsKey = promptString(reader, keepLabel("AWS Access Key ID", savedID), "")
				}
				keepPair := awsKey == "" && savedID != ""
				if awsSecret == "" && !keepPair {
					awsSecret = promptString(reader, "AWS Secret Access Key", "")
				}
			case "profile":
				if awsProfile == "" {
					awsProfile = promptString(reader, "AWS Profile name", valueOrDefault(config.EnvValue(savedKeys["AWS_PROFILE"]), "default"))
				}
			case "api-keys":
				if bedrockAPIKey == "" {
					bedrockAPIKey = promptString(reader, keepLabel("Bedrock API Key", savedKeys["AWS_BEARER_TOKEN_BEDROCK"]), "")
				}
			}

		case "anthropic":
			if apiKey == "" {
				apiKey = promptString(reader, keepLabel("Anthropic API Key", savedKeys["ANTHROPIC_API_KEY"]), "")
			}

		case "litellm":
			if proxyURL == "" {
				if savedProxyURL != "" {
					proxyURL = valueOrDefault(promptString(reader, keepLabel("LiteLLM proxy URL", savedProxyURL), ""), savedProxyURL)
				} else {
					proxyURL = promptString(reader, "LiteLLM proxy URL", "http://localhost:4000")
				}
			}
			if proxyKey == "" {
				label := "LiteLLM API key (blank if none)"
				if config.EnvValue(savedKeys["LITELLM_API_KEY"]) != "" && proxyURL == savedProxyURL {
					label = "LiteLLM API key (Enter keeps the saved one)"
				}
				proxyKey = promptString(reader, label, "")
			}
		}

		if model == "" {
			output.Info("")
			output.Info("  Model aliases: " + strings.Join(config.AliasNames(), ", "))
			model = promptString(reader, "Model", config.DefaultModelAlias)
		}
	}

	// With no prompt and no flag, the saved key still needs its auth method or proxy.
	if provider == "bedrock" && authMethod == "" {
		authMethod = savedAuth
	}
	if provider == "litellm" && proxyURL == "" {
		proxyURL = savedProxyURL
	}

	if model != "" && config.IsRetiredModel(config.ResolveModelAlias(provider, model)) {
		output.Warning(fmt.Sprintf("model %q is retired and askbox will fail with it; use an alias (%s) or a current ID", model, strings.Join(config.AliasNames(), ", ")))
	}

	// ── Step 3: Arch-hub URL ──
	// askbox.env comes first: that is where a user moves askbox to another hub.
	savedEnvHub := config.EnvValue(savedEnv["ARCH_HUB_URL"])
	savedHub := savedEnvHub
	if savedHub == "" && cfg.ArchHub != nil {
		savedHub = cfg.ArchHub.URL
	}
	if archHub == "" && cmd.Flags().Changed("arch-hub") {
		// --arch-hub "" asks for no hub, and no token for one.
		savedHub, cfg.ArchHub = "", nil
		delete(savedEnv, "GITHUB_TOKEN")
	}
	if archHub == "" && !setupNonInterFlag && !output.AgentMode {
		output.Info("")
		label := "Arch-hub git URL (blank to skip)"
		if savedHub != "" {
			label = "Arch-hub git URL (Enter keeps the saved one)"
		}
		archHub = promptString(reader, label, "")
	}
	if archHub == "" && savedHub != "" {
		archHub = savedHub
		output.Success("Kept the saved arch-hub (no new one given)")
	}

	// ── Step 4: Save config ──
	cfg.Provider = &config.ProviderConfig{
		Name:       provider,
		Region:     region,
		AuthMethod: authMethod,
		Model:      model,
		ProxyURL:   proxyURL,
	}
	if archHub != "" && (cfg.ArchHub == nil || cfg.ArchHub.URL != archHub) {
		cfg.ArchHub = &config.ArchHubConfig{URL: archHub}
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

	if kept := keepSavedKey(envVars, savedKeys, authMethod); kept != "" {
		output.Success(fmt.Sprintf("Kept the saved %s (same provider, no new one given)", kept))
	}

	// The saved GitHub token belongs to the hub it was saved with. GH_TOKEN, used below
	// for a github.com hub, is newer.
	useGHToken := os.Getenv("GH_TOKEN") != "" && strings.Contains(archHub, "github.com")
	if envVars["GITHUB_TOKEN"] == "" && config.EnvValue(savedEnv["GITHUB_TOKEN"]) != "" && archHub == savedEnvHub && !useGHToken {
		envVars["GITHUB_TOKEN"] = savedEnv["GITHUB_TOKEN"]
		output.Success("Kept the saved GITHUB_TOKEN (arch-hub not changed)")
	}

	// Ensure GITHUB_TOKEN is set for private GitHub arch-hub repos
	if archHub != "" && strings.Contains(archHub, "github.com") && envVars["GITHUB_TOKEN"] == "" {
		// Try harder: check all common locations
		ghToken := os.Getenv("GITHUB_TOKEN")
		if ghToken == "" {
			ghToken = os.Getenv("GH_TOKEN")
		}
		if ghToken == "" {
			rsVars := config.DetectRepoSwarmConfig()
			if rsVars != nil {
				ghToken = rsVars["GITHUB_TOKEN"]
			}
		}
		if ghToken != "" {
			envVars["GITHUB_TOKEN"] = ghToken
		} else if !setupNonInterFlag && !output.AgentMode {
			output.Warning("Your arch-hub appears to be on GitHub but no GITHUB_TOKEN was found.")
			output.Info("  Private repos need a token for cloning.")
			ghToken = promptString(reader, "GitHub Token (blank to skip)", "")
			if ghToken != "" {
				envVars["GITHUB_TOKEN"] = ghToken
			}
		} else {
			output.Warning("No GITHUB_TOKEN found — private arch-hub repos will fail to clone.")
			output.Info("  Set it with: echo 'GITHUB_TOKEN=ghp_xxx' >> " + filepath.Join(dataDir, "askbox.env"))
		}
	}

	envPath := filepath.Join(dataDir, "askbox.env")
	if err := writeEnvFile(envPath, envVars); err != nil {
		return fmt.Errorf("write env file: %w", err)
	}
	output.Success(fmt.Sprintf("Env file written to %s", envPath))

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

// keepSavedKey copies the saved credential into vars when setup got no new one.
// saved must be from the same provider. It returns the names of what it kept.
func keepSavedKey(vars, saved map[string]string, authMethod string) string {
	var names []string
	switch vars["CLAUDE_PROVIDER"] {
	case "anthropic":
		names = []string{"ANTHROPIC_API_KEY"}
	case "litellm":
		// A key must not go to another proxy than the one it was given for.
		if vars["ANTHROPIC_BASE_URL"] == config.EnvValue(saved["ANTHROPIC_BASE_URL"]) {
			names = []string{"LITELLM_API_KEY"}
		}
	case "bedrock":
		switch authMethod {
		case "access-keys":
			names = []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"}
		case "profile":
			names = []string{"AWS_PROFILE"}
		case "api-keys":
			names = []string{"AWS_BEARER_TOKEN_BEDROCK"}
		}
	}
	// All or nothing: a new key ID must not get the old secret.
	for _, name := range names {
		if vars[name] != "" || config.EnvValue(saved[name]) == "" {
			return ""
		}
	}
	for _, name := range names {
		vars[name] = saved[name]
	}
	return strings.Join(names, " and ")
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
func keepLabel(label, saved string) string {
	if config.EnvValue(saved) == "" {
		return label
	}
	return label + " (Enter keeps the saved one)"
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
