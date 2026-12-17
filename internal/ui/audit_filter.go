package ui

import (
	"errors"
	"strings"
	"time"
)

var errBadAuditTime = errors.New("bad audit time")

// parseAuditTime parses a UTC date, date with time, or RFC 3339 timestamp
// from the Audit page's Since/Until inputs. A date-only Until covers that
// entire UTC day (exclusive upper bound at the next midnight UTC).
func parseAuditTime(raw string, isUntil bool) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.UTC); err == nil {
		if isUntil {
			return t.Add(24 * time.Hour), nil
		}
		return t, nil
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
	} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errBadAuditTime
}

// auditFormError is one validation error shown beside the Audit filter form.
// Message contains no bare digits or absence words, keeping examples in Code.
type auditFormError struct {
	Message string
	Code    string
}

// auditPersonChoice is one disambiguation link when a Person name matches
// more than one person in visible audit rows.
type auditPersonChoice struct {
	Display string
	Person  string
	Href    string
}
