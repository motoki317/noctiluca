package output

import "strings"

func Redact(text, bearer string) string {
	if bearer == "" {
		return text
	}
	return strings.ReplaceAll(text, bearer, "[redacted]")
}

const Limit = 4096

type Tail struct {
	Bearer string
	Cut    bool
	data   []byte
}

func (t *Tail) Write(p []byte) (int, error) {
	n := len(p)
	if len(t.data)+n > Limit {
		t.Cut = true
	}
	limit := Limit + len(t.Bearer)
	if len(p) >= limit {
		t.data = append(t.data[:0], p[len(p)-limit:]...)
	} else {
		if extra := len(t.data) + len(p) - limit; extra > 0 {
			copy(t.data, t.data[extra:])
			t.data = t.data[:len(t.data)-extra]
		}
		t.data = append(t.data, p...)
	}
	return n, nil
}

func (t *Tail) String() string {
	text := string(t.data)
	start := max(0, len(text)-Limit)
	if start > 0 && t.Bearer != "" {
		end := min(len(text), start+len(t.Bearer)-1)
		if match := strings.LastIndex(text[:end], t.Bearer); match >= 0 && match+len(t.Bearer) > start {
			start = match
		}
	}
	return Redact(text[start:], t.Bearer)
}
