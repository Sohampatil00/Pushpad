package security

import (
	"io"
	"regexp"
	"strings"
)

var secretPattern = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*bearer\s+|token\s*[:=]\s*|password\s*[:=]\s*|secret\s*[:=]\s*)([^\s,;]+)|\b(ghp_[A-Za-z0-9_]+|github_pat_[A-Za-z0-9_]+|x-access-token:[^\s]+)\b`)

type RedactingWriter struct{ Destination io.Writer }

func (w RedactingWriter) Write(data []byte) (int, error) {
	if w.Destination == nil {
		return len(data), nil
	}
	redacted := secretPattern.ReplaceAllStringFunc(string(data), func(value string) string {
		lower := strings.ToLower(value)
		if strings.Contains(lower, "authorization") {
			return "Authorization: Bearer [REDACTED]"
		}
		if strings.Contains(lower, "ghp_") || strings.Contains(lower, "github_pat_") || strings.Contains(lower, "x-access-token:") {
			return "[REDACTED]"
		}
		if index := strings.IndexAny(value, "=:"); index >= 0 {
			return value[:index+1] + "[REDACTED]"
		}
		return "[REDACTED]"
	})
	n, err := w.Destination.Write([]byte(redacted))
	if err != nil {
		return 0, err
	}
	if n != len(redacted) {
		return 0, io.ErrShortWrite
	}
	return len(data), nil
}
