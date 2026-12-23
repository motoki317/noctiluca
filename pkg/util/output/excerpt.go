package output

import "strings"

func Excerpt(text string) string {
	chars := []rune(strings.Join(strings.Fields(text), " "))
	if len(chars) > 80 {
		return string(chars[:80]) + "…"
	}
	return string(chars)
}
