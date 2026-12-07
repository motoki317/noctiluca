package shellquote

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCommand(t *testing.T) {
	require.Equal(t, `'a=b' plain '' 'owner'\''s dir'`, Command([]string{"a=b", "plain", "", "owner's dir"}))
}
