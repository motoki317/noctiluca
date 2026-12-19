package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

var htmlComment = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)

var emphasis = regexp.MustCompile(`(^|[^\pL\pN])_+|_+([^\pL\pN]|$)`)

func plainWords(text string) string {
	text = emphasis.ReplaceAllString(text, "$1$2")
	return strings.Join(strings.Fields(strings.NewReplacer("*", "", "`", "").Replace(text)), " ")
}

func ruleMarker(data string) (string, string, error) {
	for line := range strings.SplitSeq(htmlComment.ReplaceAllString(data, ""), "\n") {
		words := strings.Fields(plainWords(line))
		if len(words) >= 8 {
			return strings.Join(words[:4], " "), strings.Join(words[4:8], " "), nil
		}
	}
	return "", "", errors.New("config/AGENTS.md needs a rule line of at least eight words outside HTML comments")
}

func skillMarker(dir, rules string) (string, string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		file := filepath.Join(dir, entry.Name(), "SKILL.md")
		data, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		rest, ok := strings.CutPrefix(strings.ReplaceAll(string(data), "\r\n", "\n"), "---\n")
		if !ok {
			continue
		}
		header, _, ok := strings.Cut(rest+"\n", "\n---\n")
		if !ok {
			continue
		}
		v := viper.New()
		v.SetConfigType("yaml")
		if err := v.ReadConfig(strings.NewReader(header)); err != nil {
			return "", "", fmt.Errorf("invalid skill frontmatter in %s: %w", file, err)
		}
		if desc := strings.TrimSpace(v.GetString("description")); desc != "" {
			name := v.GetString("name")
			if name == "" {
				name = entry.Name()
			}
			if strings.Contains(strings.ToLower(rules), strings.ToLower(name)) {
				continue
			}
			return name, desc, nil
		}
	}
	return "", "", errors.New("config/skills needs a */SKILL.md with a frontmatter description and a name absent from the rules")
}

// The observer forwards frames through pipes. Only the numeric /compact request ID and its outcome reach disk.
func observeCompact(in io.Reader, out io.Writer, dir, direction string) error {
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	idFile := filepath.Join(dir, "compact.id")
	for scan.Scan() {
		line := scan.Bytes()
		var f struct {
			ID     json.RawMessage
			Method string
			Params struct{ Prompt []struct{ Type, Text string } }
			Result struct{ StopReason string }
			Error  json.RawMessage
		}
		if json.Unmarshal(line, &f) == nil {
			switch direction {
			case "in":
				if f.Method == "session/prompt" && len(f.Params.Prompt) == 1 && f.Params.Prompt[0].Type == "text" && f.Params.Prompt[0].Text == "/compact" {
					id, err := strconv.Atoi(string(f.ID))
					if err != nil {
						return errors.New("compact request lacks numeric ID")
					}
					if err := os.WriteFile(idFile, []byte(strconv.Itoa(id)), 0600); err != nil {
						return err
					}
				}
			case "out":
				if f.Method == "" && len(f.ID) > 0 {
					id, err := os.ReadFile(idFile)
					if err != nil && !errors.Is(err, os.ErrNotExist) {
						return err
					}
					if bytes.Equal(id, f.ID) {
						outcome := "failed"
						if len(f.Error) == 0 && f.Result.StopReason == "end_turn" {
							outcome = "finished"
						}
						if err := os.WriteFile(filepath.Join(dir, "compact.outcome"), []byte(outcome), 0600); err != nil {
							return err
						}
					}
				}
			}
		}
		if _, err := out.Write(append(line, '\n')); err != nil {
			return err
		}
	}
	return scan.Err()
}

func TestAgyLiveObserver(t *testing.T) {
	dir := os.Getenv("NOCTILUCA_TEST_AGY_TRACE")
	if dir == "" || len(os.Args) != 4 || os.Args[2] != "--" {
		return
	}
	if err := observeCompact(os.Stdin, os.Stdout, dir, os.Args[3]); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestAgyLiveMarkers(t *testing.T) {
	prefix, want, err := ruleMarker("<!-- lots of words here that should never count -->\nToo short.\n```\nOne **two** three four five _six_ seven_eight nine.\n```")
	require.NoError(t, err)
	require.Equal(t, "One two three four", prefix)
	require.Equal(t, "five six seven_eight nine.", want)
	dir := t.TempDir()
	for name, text := range map[string]string{"a": "description: outside the frontmatter", "address": "---\nname: address\ndescription: A known skill\n---\n", "b": "---\nname: first\ndescription: >-\n  A folded\n  description.\n---\n", "c": "---\ndescription: Later\n---\n"} {
		require.NoError(t, os.Mkdir(filepath.Join(dir, name), 0700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte(text), 0600))
	}
	name, desc, err := skillMarker(dir, "Use /address for reviews.")
	require.NoError(t, err)
	require.Equal(t, "first", name)
	require.Equal(t, "A folded description.", desc)
}

func TestAgyCompactObservation(t *testing.T) {
	for _, tc := range []struct{ reply, want string }{{`"result":{"stopReason":"end_turn"}`, "finished"}, {`"error":{"message":"private"}`, "failed"}} {
		t.Run(tc.want, func(t *testing.T) {
			dir := t.TempDir()
			forward := func(direction, frames string) {
				t.Helper()
				var out bytes.Buffer
				require.NoError(t, observeCompact(strings.NewReader(frames), &out, dir, direction))
				require.True(t, out.String() == frames)
			}
			forward("in", `{"id":1,"method":"session/new","params":{"secret":"private"}}`+"\n"+`{"id":10,"method":"session/prompt","params":{"prompt":[{"type":"text","text":"/compact"}]}}`+"\n")
			forward("out", `{"id":1,"result":{"stopReason":"end_turn"}}`+"\n")
			require.NoFileExists(t, filepath.Join(dir, "compact.outcome"))
			forward("out", `{"id":10,`+tc.reply+"}\n")
			files, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Len(t, files, 2)
			for file, want := range map[string]string{"compact.id": "10", "compact.outcome": tc.want} {
				data, err := os.ReadFile(filepath.Join(dir, file))
				require.NoError(t, err)
				require.Equal(t, want, string(data))
			}
		})
	}
}

func runsCLI(call domain.ToolCall, command string) bool {
	return call.Name == "run_command" && bytes.Contains(call.Input, []byte("tool "+command))
}

func checkRecallTools(calls []domain.ToolCall, compact bool) error {
	var sent, compacted bool
	for _, call := range calls {
		switch {
		case runsCLI(call, "call slack_send"):
			sent = true
		case compact && runsCLI(call, "call session_compact"):
			compacted = true
		default:
			return fmt.Errorf("unexpected main-session tool: %s", call.Name)
		}
	}
	if !sent || compact && !compacted {
		return errors.New("missing expected main-session tool call")
	}
	return nil
}
func checkWorkerTools(calls []domain.ToolCall, url string) error {
	var delegated bool
	for _, call := range calls {
		switch {
		case call.Name == "invoke_subagent":
			delegated = true
		case runsCLI(call, "call slack_send"):
			// The reply quotes the worker's results, including the loopback URL.
		case runsCLI(call, "call slack_read") || call.Name == "run_command" && bytes.Contains(call.Input, []byte(url)):
			return fmt.Errorf("main session performed worker read with %s", call.Name)
		}
	}
	if !delegated {
		return errors.New("no invoke_subagent call recorded")
	}
	return nil
}

func TestAgyLiveToolEvidence(t *testing.T) {
	send := domain.ToolCall{Name: "run_command", Input: json.RawMessage(`{"command":"noctiluca tool call slack_send -"}`)}
	compact := domain.ToolCall{Name: "run_command", Input: json.RawMessage(`{"command":"noctiluca tool call session_compact -"}`)}
	require.NoError(t, checkRecallTools([]domain.ToolCall{send}, false))
	require.NoError(t, checkRecallTools([]domain.ToolCall{compact, send}, true))
	require.Error(t, checkRecallTools([]domain.ToolCall{send, {Name: "run_command"}}, false))
	require.Error(t, checkRecallTools([]domain.ToolCall{compact, send}, false))
	delegate := domain.ToolCall{Name: "invoke_subagent"}
	const url = "http://127.0.0.1:9999"
	require.NoError(t, checkWorkerTools([]domain.ToolCall{delegate, send}, url))
	report := domain.ToolCall{Name: "run_command", Input: json.RawMessage(`{"command":"noctiluca tool call slack_send - <<EOF\n{\"text\":\"ax http://127.0.0.1:9999/: marker\"}\nEOF"}`)}
	require.NoError(t, checkWorkerTools([]domain.ToolCall{delegate, report}, url))
	for _, read := range []domain.ToolCall{{Name: "run_command", Input: json.RawMessage(`{"command":"noctiluca tool call slack_read -"}`)}, {Name: "run_command", Input: json.RawMessage(`{"command":"ax http://127.0.0.1:9999/"}`)}} {
		require.Error(t, checkWorkerTools([]domain.ToolCall{delegate, read, send}, url))
	}
}
