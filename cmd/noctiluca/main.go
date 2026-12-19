package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/cli/browser"
	"github.com/spf13/cobra"

	"github.com/motoki317/noctiluca/pkg/infrastructure/mcpclient"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

var (
	version  = "dev"
	revision = "unknown"
)

func newRootCommand() *cobra.Command {
	var configPath string
	root := &cobra.Command{
		Use:           "noctiluca",
		Short:         "A lightweight wrapper around your coding agent",
		Version:       fmt.Sprintf("%s (%s)", version, revision),
		SilenceUsage:  true,
		SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
	}
	root.PersistentFlags().StringVarP(&configPath, "config", "c", "", "YAML config file (default: config.yaml, if present)")
	root.AddCommand(&cobra.Command{
		Use:   "run",
		Short: "Run noctiluca",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			config, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			logger := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: config.logLevel}))
			previous := slog.Default()
			slog.SetDefault(logger)
			defer slog.SetDefault(previous)
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			app, err := newApplication(ctx, config, logger)
			if err != nil {
				return err
			}
			logger.InfoContext(ctx, "Starting noctiluca", "version", version, "revision", revision)
			return app.Start(ctx)
		},
	}, &cobra.Command{
		Use:   "check-config",
		Short: "Check the config without starting noctiluca",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			config, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			if _, err := config.prepareRun(); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.ErrOrStderr(), "Config OK")
			return err
		},
	}, &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), root.Version)
			return err
		},
	})
	root.AddCommand(&cobra.Command{
		Use: "mcp-login <server>", Short: "Authorize a configured MCP server", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			config, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			for _, server := range config.MCPServers {
				if server.Name != args[0] {
					continue
				}
				clientSecret, err := server.ClientSecretRef.read(false)
				if err != nil {
					return fmt.Errorf("MCP server %s client_secret: %w", server.Name, err)
				}
				db, err := repository.New(cmd.Context(), config.Database)
				if err != nil {
					return err
				}
				defer db.Close()
				ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
				defer stop()
				var readInput sync.Once
				prompt := func(raw string, paste func(string) bool) {
					fmt.Fprintln(cmd.ErrOrStderr(), "If the redirect fails, paste the full URL from the browser here and press Enter.")
					_ = openBrowser(raw)
					readInput.Do(func() { go readRedirects(cmd.InOrStdin(), cmd.ErrOrStderr(), paste) })
				}
				if err := mcpclient.Login(ctx, server.ServerConfig, clientSecret, repository.NewOAuthTokenRepository(db), cmd.OutOrStdout(), prompt); err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.ErrOrStderr(), "MCP login saved")
				return err
			}
			return errors.New("MCP server is not configured")
		},
	})
	followup := &cobra.Command{
		Use: "followup", Short: "Inspect the agent's open followups", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	followup.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List open followups in ID order",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			config, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			db, err := repository.OpenReadOnly(config.Database)
			if err != nil {
				return err
			}
			defer db.Close()
			followups, err := repository.NewFollowupRepository(db).List(cmd.Context())
			if err != nil {
				return fmt.Errorf("list followups in %s: %w", config.Database.Path, err)
			}
			for _, followup := range followups {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%d: %s\n  next: %s\n", followup.ID, followup.Request, followup.Next); err != nil {
					return err
				}
			}
			return nil
		},
	})
	root.AddCommand(followup, newToolCommand())
	return root
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := newRootCommand().Execute(); err != nil {
		slog.Error("Command failed", "error", err)
		os.Exit(1)
	}
}

var openBrowser = func(url string) error {
	browser.Stdout, browser.Stderr = io.Discard, io.Discard
	return browser.OpenURL(url)
}

func readRedirects(input io.Reader, output io.Writer, paste func(string) bool) {
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		if !paste(strings.TrimSpace(scanner.Text())) {
			fmt.Fprintln(output, "Invalid redirect URL or state. Paste the full URL for this login.")
		}
	}
	if scanner.Err() != nil {
		fmt.Fprintln(output, "Cannot read a redirect URL. Use the browser callback or restart mcp-login.")
	}
}
