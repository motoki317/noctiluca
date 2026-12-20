package memory

import (
	"context"
	"fmt"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func Procedure(_ context.Context, name, reminder string) (string, error) {
	if name != domain.HeartbeatSchedule && name != domain.RestSchedule {
		return "", fmt.Errorf("unknown procedure %q", name)
	}
	return prompts.Render(name, prompts.Inventory{Followups: reminder}) + "\n", nil
}
