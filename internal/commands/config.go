package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/reposwarm/ask-cli/internal/config"
	"github.com/reposwarm/ask-cli/internal/output"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage ask configuration",
}

var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show current configuration",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.Load()

		if output.JSONMode {
			return output.JSON(cfg)
		}

		fmt.Printf("⚙️  Configuration (%s)\n\n", config.Path())
		fmt.Printf("  serverUrl:  %s\n", cfg.ServerURL)
		fmt.Printf("  adapter:    %s\n", valueOrDefault(cfg.Adapter, "(default)"))
		fmt.Printf("  model:      %s\n", valueOrDefault(cfg.Model, "(default)"))

		if cfg.Provider != nil && cfg.Provider.Name != "" {
			fmt.Printf("\n  Provider:\n")
			fmt.Printf("    name:       %s\n", cfg.Provider.Name)
			if cfg.Provider.Region != "" {
				fmt.Printf("    region:     %s\n", cfg.Provider.Region)
			}
			if cfg.Provider.AuthMethod != "" {
				fmt.Printf("    auth:       %s\n", cfg.Provider.AuthMethod)
			}
			if cfg.Provider.Model != "" {
				fmt.Printf("    model:      %s\n", cfg.Provider.Model)
			}
			if cfg.Provider.ProxyURL != "" {
				fmt.Printf("    proxyUrl:   %s\n", cfg.Provider.ProxyURL)
			}
		}

		if cfg.ArchHub != nil && cfg.ArchHub.URL != "" {
			fmt.Printf("\n  Arch-hub:\n")
			fmt.Printf("    url:        %s\n", cfg.ArchHub.URL)
			if cfg.ArchHub.Branch != "" {
				fmt.Printf("    branch:     %s\n", cfg.ArchHub.Branch)
			}
		}

		fmt.Printf("\n  Data dir:   %s\n", config.DataDir())
		return nil
	},
}

var configSetCmd = &cobra.Command{
	Use:   "set <key> <value>",
	Short: "Set a configuration value",
	Long: fmt.Sprintf(`Set a configuration value.

Valid keys: %v

Examples:
  ask config set serverUrl http://askbox.internal:8082
  ask config set adapter strands
  ask config set model opus
  ask config set model us.anthropic.claude-sonnet-5-5`, config.ValidKeys),
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		key, value := args[0], args[1]
		// File only: what is saved must not pick up ASK_SERVER_URL.
		// A config.json that cannot be parsed is an error: saving over it
		// would lose the settings it still holds.
		cfg, err := config.LoadFileForEdit()
		if err != nil {
			output.Error(err.Error(), "")
			return err
		}

		if err := cfg.Set(key, value); err != nil {
			output.Error(err.Error(), "")
			return err
		}

		if err := config.Save(cfg); err != nil {
			output.Error(err.Error(), "")
			return err
		}

		output.Success(fmt.Sprintf("Set %s = %s", key, value))
		return nil
	},
}

func init() {
	configCmd.AddCommand(configShowCmd)
	configCmd.AddCommand(configSetCmd)
}

func valueOrDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
