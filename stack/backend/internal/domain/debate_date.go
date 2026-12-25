package domain

import (
	"context"
	"fmt"
	"time"
)

// The "debate day" mode judges a video's claims only against what was public
// before the day of the debate. The debate date is a UTC midnight; its zero
// value means the mode is off. It belongs to one analysis run and travels in the
// context, so only the places that find or judge evidence need to know about it.

type debateDateKey struct{}

// WithDebateDate returns a context whose evidence lookups and verdicts are
// limited to what was public before debateDate. A zero date changes nothing.
func WithDebateDate(ctx context.Context, debateDate time.Time) context.Context {
	if debateDate.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, debateDateKey{}, debateDate)
}

// DebateDateFrom returns the debate date of the run, or the zero time when the
// mode is off.
func DebateDateFrom(ctx context.Context) time.Time {
	debateDate, _ := ctx.Value(debateDateKey{}).(time.Time)
	return debateDate
}

// firstDebateYear bounds the accepted dates: a mistyped year such as 0022 would
// silently leave out all the evidence, and one such as 2202 would leave out none.
const firstDebateYear = 1900

// ParseDebateDate reads a YYYY-MM-DD date. An empty string is the zero date.
func ParseDebateDate(day string) (time.Time, error) {
	if day == "" {
		return time.Time{}, nil
	}
	debateDate, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return time.Time{}, fmt.Errorf("domain: debate date %q: %w", day, err)
	}
	if debateDate.Year() < firstDebateYear || debateDate.After(time.Now()) {
		return time.Time{}, fmt.Errorf("domain: debate date %q is not between %d and today", day, firstDebateYear)
	}
	return debateDate, nil
}

// FormatDebateDate renders a debate date as YYYY-MM-DD, empty when unset.
func FormatDebateDate(debateDate time.Time) string {
	if debateDate.IsZero() {
		return ""
	}
	return debateDate.Format(time.DateOnly)
}
