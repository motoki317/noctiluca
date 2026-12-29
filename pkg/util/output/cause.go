package output

import "regexp"

var causeIdentifier = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

// Owner notices can include CLI error identifiers, but not free-form diagnostics.
func IsCauseIdentifier(value string) bool { return causeIdentifier.MatchString(value) }
