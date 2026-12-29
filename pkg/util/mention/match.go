package mention

import (
	"strings"
	"unicode/utf8"
)

func ASCIIWord(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '-'
}
func DottedWord(s string) bool { return len(s) > 1 && s[0] == '.' && ASCIIWord(s[1]) }
func Boundary(s string) bool {
	return s == "" || !ASCIIWord(s[0]) && s[0] != '/' && !DottedWord(s)
}

// Case folding can match runes with different UTF-8 lengths.
func prefixBytes(s, name string) int {
	i := 0
	for _, r := range name {
		c, n := utf8.DecodeRuneInString(s[i:])
		if n == 0 || c != r && !strings.EqualFold(string(c), string(r)) {
			return 0
		}
		i += n
	}
	return i
}

// Match returns the length of the longest name that s starts with and that ends there. ASCII text, but not Japanese,
// continues a name, because Japanese is written without spaces.
func Match(s string, names ...string) int {
	best := 0
	for _, name := range names {
		if n := prefixBytes(s, name); n > best && Boundary(s[n:]) {
			best = n
		}
	}
	return best
}
