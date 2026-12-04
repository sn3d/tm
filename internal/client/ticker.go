package client

import (
	"fmt"
	"regexp"
	"strings"
)

// TickerMaxLen is the max ticker length. It keeps `TICKER/#id` short in a
// terminal column but fits a name like "infrastructure".
const TickerMaxLen = 15

// tickerRE does not allow `/` because it separates parts of a TaskRef.
// It does not allow `_` so tickers do not look like slugs.
var tickerRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{0,14}$`)

// CanonicalTicker trims, validates and lowercases a ticker. Tickers are not
// case-sensitive, so `TM` and `tm` are the same project.
func CanonicalTicker(s string) (string, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", fmt.Errorf("ticker is empty")
	}
	if !tickerRE.MatchString(trimmed) {
		return "", fmt.Errorf("invalid ticker %q: must start with a letter, "+
			"contain only letters, digits and dashes, and be at most %d characters",
			s, TickerMaxLen)
	}
	return strings.ToLower(trimmed), nil
}

// DeriveTicker guesses a ticker from a string such as a directory name. It
// uses the last usable segment, because that is usually the repo name:
// "-Users-me-src-tm" gives "tm". It returns ("", false) when no segment is
// usable.
func DeriveTicker(s string) (string, bool) {
	segments := strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '/' || r == '_' || r == '.' || r == ' '
	})
	// Skip segments that cannot be a ticker, such as "2" in "repo-2".
	for i := len(segments) - 1; i >= 0; i-- {
		if cand, ok := sanitizeTickerCandidate(segments[i]); ok {
			return cand, true
		}
	}
	return "", false
}

// sanitizeTickerCandidate keeps only letters and digits, removes leading
// digits, and cuts to TickerMaxLen. It returns ("", false) when nothing stays.
func sanitizeTickerCandidate(s string) (string, bool) {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	out := b.String()
	out = strings.TrimLeft(out, "0123456789")
	if out == "" {
		return "", false
	}
	if len(out) > TickerMaxLen {
		out = out[:TickerMaxLen]
	}
	return out, true
}
