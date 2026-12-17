package memory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

var entryMarker = regexp.MustCompile(`(?m)^([-*+]|[0-9]+\.) `)

func Procedure(store domain.MemoryStore, events domain.EventRepository) func(context.Context, string) (string, error) {
	return func(ctx context.Context, name string) (string, error) {
		if name != domain.HeartbeatSchedule && name != domain.RestSchedule {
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
		var files []prompts.Entry
		for _, path := range paths {
			text, err := store.Read(ctx, path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			file := prompts.Entry{Path: path, Bytes: len(text)}
			if path == "short-term.md" {
				count := len(entryMarker.FindAllString(text, -1))
				file.Entries = &count
			}
			if at, ok := reads[path]; ok {
				file.Read = at.Local().Format(time.DateOnly)
			}
			files = append(files, file)
		}
		return prompts.Render(name, nil) + "\n\n" + prompts.Render("inventory", files) + "\n", nil
	}
}
