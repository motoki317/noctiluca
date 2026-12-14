package memory

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
)

//go:embed heartbeat.md
var heartbeatFrame string

// Original text: MIT (LICENSE). Research ideas: ACE, Reflexion, Letta, and Mem0.
// Sources retain their own licenses. See THIRD_PARTY_NOTICES.md.
//
//go:embed rest.md
var restFrame string

var entryMarker = regexp.MustCompile(`(?m)^([-*+]|[0-9]+\.) `)

func Procedure(store domain.MemoryStore) func(context.Context, string) (string, error) {
	return func(ctx context.Context, name string) (string, error) {
		var frame string
		switch name {
		case domain.HeartbeatSchedule:
			frame = heartbeatFrame
		case domain.RestSchedule:
			frame = restFrame
		default:
			return "", fmt.Errorf("unknown procedure %q", name)
		}

		paths, err := store.List(ctx, "")
		if err != nil {
			return "", err
		}
		slices.Sort(paths)
		var input strings.Builder
		input.WriteString(frame)
		input.WriteString("\nMemory files (bytes):\n")
		for _, path := range paths {
			if strings.HasPrefix(path, "owner/") {
				continue
			}
			text, err := store.Read(ctx, path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&input, "- %s: %d", path, len(text))
			if path == "short-term.md" {
				fmt.Fprintf(&input, ", %d entries", len(entryMarker.FindAllString(text, -1)))
			}
			input.WriteByte('\n')
		}
		return input.String(), nil
	}
}
