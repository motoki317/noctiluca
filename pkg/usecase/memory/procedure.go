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
	"time"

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

func Procedure(store domain.MemoryStore, events domain.EventRepository) func(context.Context, string) (string, error) {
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
		paths = slices.DeleteFunc(paths, func(path string) bool { return strings.HasPrefix(path, "owner/") })
		slices.Sort(paths)
		var reads map[string]time.Time
		if events != nil {
			reads, err = events.LastMemoryReads(ctx, store.Dir(), paths)
			if err != nil {
				return "", err
			}
		}
		var input strings.Builder
		input.WriteString(frame)
		input.WriteString("\nMemory files (last read in local time):\n")
		for _, path := range paths {
			text, err := store.Read(ctx, path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&input, "- %s — bytes: %d", path, len(text))
			if path == "short-term.md" {
				fmt.Fprintf(&input, ", entries: %d", len(entryMarker.FindAllString(text, -1)))
			}
			if at, ok := reads[path]; ok {
				fmt.Fprintf(&input, ", read %s\n", at.Local().Format(time.DateOnly))
			} else {
				input.WriteString(", never read\n")
			}
		}
		return input.String(), nil
	}
}
