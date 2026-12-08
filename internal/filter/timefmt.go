package filter

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// DefaultSubfolderName is the conventional start-date folder format.
const DefaultSubfolderName = "YYYY-MM-DD"

var timeFormatTokens = []struct {
	token string
	repl  func(time.Time) string
	pat   string
}{
	{"YYYY", func(t time.Time) string { return t.Format("2006") }, `\d{4}`},
	{"YY", func(t time.Time) string { return t.Format("06") }, `\d{2}`},
	{"MM", func(t time.Time) string { return t.Format("01") }, `\d{2}`},
	{"DD", func(t time.Time) string { return t.Format("02") }, `\d{2}`},
	{"HH", func(t time.Time) string { return t.Format("15") }, `\d{2}`},
	{"mm", func(t time.Time) string { return t.Format("04") }, `\d{2}`},
	{"ss", func(t time.Time) string { return t.Format("05") }, `\d{2}`},
	{"M", func(t time.Time) string { return fmt.Sprintf("%d", int(t.Month())) }, `\d{1,2}`},
	{"D", func(t time.Time) string { return fmt.Sprintf("%d", t.Day()) }, `\d{1,2}`},
}

// normalizeTimeFormat strips optional <...> wrappers.
func normalizeTimeFormat(format string) string {
	format = strings.TrimSpace(format)
	if len(format) >= 2 && format[0] == '<' && format[len(format)-1] == '>' {
		return strings.TrimSpace(format[1 : len(format)-1])
	}
	return format
}

// ExpandTimeFormat expands conventional tokens (YYYY, MM, DD, …) in format
// using t. Rejects empty results, "..", and path separators.
func ExpandTimeFormat(format string, t time.Time) (string, error) {
	format = normalizeTimeFormat(format)
	if format == "" {
		return "", fmt.Errorf("empty datetime format")
	}
	var b strings.Builder
	i := 0
	for i < len(format) {
		matched := false
		for _, tok := range timeFormatTokens {
			if strings.HasPrefix(format[i:], tok.token) {
				b.WriteString(tok.repl(t))
				i += len(tok.token)
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		b.WriteByte(format[i])
		i++
	}
	out := b.String()
	if out == "" {
		return "", fmt.Errorf("datetime format %q expands to empty", format)
	}
	if strings.Contains(out, "..") || strings.ContainsAny(out, `/\`) {
		return "", fmt.Errorf("datetime format %q expands to unsafe name %q", format, out)
	}
	return out, nil
}

// ValidateTimeFormat expands format against a probe instant.
func ValidateTimeFormat(format string) error {
	_, err := ExpandTimeFormat(format, time.Date(2006, 1, 2, 15, 4, 5, 0, time.UTC))
	return err
}

// subfolderNameRegexp builds a regex matching names produced by format.
func subfolderNameRegexp(format string) (*regexp.Regexp, error) {
	format = normalizeTimeFormat(format)
	if format == "" {
		return nil, fmt.Errorf("empty datetime format")
	}
	var b strings.Builder
	b.WriteString("^")
	i := 0
	for i < len(format) {
		matched := false
		for _, tok := range timeFormatTokens {
			if strings.HasPrefix(format[i:], tok.token) {
				b.WriteString(tok.pat)
				i += len(tok.token)
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		b.WriteString(regexp.QuoteMeta(string(format[i])))
		i++
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}
