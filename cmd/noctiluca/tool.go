package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"golang.org/x/oauth2"

	"github.com/motoki317/noctiluca/pkg/domain"
)

func newToolCommand() *cobra.Command {
	tool := &cobra.Command{Use: "tool", Short: "Use the current session's tools"}
	tool.AddCommand(&cobra.Command{Use: "list [PATTERN]", Short: "List tools or describe one by name", Args: cobra.MaximumNArgs(1), RunE: runTool},
		&cobra.Command{Use: "call NAME -", Short: "Call a tool with JSON arguments from stdin", Args: cobra.ExactArgs(2), RunE: runTool})
	return tool
}

func runTool(cmd *cobra.Command, args []string) error {
	url, token := os.Getenv(domain.HubURLEnv), os.Getenv(domain.HubBearerEnv)
	if url == "" || token == "" {
		return fmt.Errorf("tool requires %s and %s from a running session", domain.HubURLEnv, domain.HubBearerEnv)
	}
	var input json.RawMessage
	if cmd.Name() == "call" {
		if args[1] != "-" {
			return errors.New("use '-' to pass JSON arguments on stdin")
		}
		data, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return err
		}
		if !json.Valid(data) {
			return errors.New("invalid JSON on stdin")
		}
		input = data
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	httpClient := oauth2.NewClient(ctx, oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token}))
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client := mcp.NewClient(&mcp.Implementation{Name: "noctiluca", Version: version}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: httpClient, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return err
	}
	defer session.Close()
	out := cmd.OutOrStdout()
	if input == nil {
		return listTools(ctx, session, out, strings.Join(args, ""))
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: args[0], Arguments: input})
	if err != nil {
		return err
	}
	var lines []string
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			lines = append(lines, text.Text)
		}
	}
	text := strings.ReplaceAll(strings.Join(lines, "\n"), token, "[redacted]")
	if result.IsError {
		return errors.New(text)
	}
	_, err = fmt.Fprintln(out, text)
	return err
}

func listTools(ctx context.Context, session *mcp.ClientSession, out io.Writer, pattern string) error {
	var matches strings.Builder
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return err
		}
		if tool.Name == pattern {
			if _, err := fmt.Fprintf(out, "%s\n%s\n", tool.Name, tool.Description); err != nil {
				return err
			}
			return json.NewEncoder(out).Encode(tool.InputSchema)
		}
		if strings.Contains(tool.Name, pattern) {
			line, _, _ := strings.Cut(tool.Description, "\n")
			fmt.Fprintf(&matches, "%s\t%s\n", tool.Name, line)
		}
	}
	_, err := io.WriteString(out, matches.String())
	return err
}
