package domain

import (
	"testing"
	"time"
)

func TestDebateDateTravelsInContext(t *testing.T) {
	t.Parallel()
	debateDate := time.Date(2022, 4, 20, 0, 0, 0, 0, time.UTC)

	if got := DebateDateFrom(t.Context()); !got.IsZero() {
		t.Errorf("DebateDateFrom without a date = %v, want zero", got)
	}
	if got := DebateDateFrom(WithDebateDate(t.Context(), debateDate)); !got.Equal(debateDate) {
		t.Errorf("DebateDateFrom = %v, want %v", got, debateDate)
	}
	if got := DebateDateFrom(WithDebateDate(t.Context(), time.Time{})); !got.IsZero() {
		t.Errorf("a zero date turned the mode on: %v", got)
	}
}

func TestParseAndFormatDebateDate(t *testing.T) {
	t.Parallel()
	for _, day := range []string{"", "2022-04-20"} {
		debateDate, err := ParseDebateDate(day)
		if err != nil {
			t.Fatalf("ParseDebateDate(%q): %v", day, err)
		}
		if got := FormatDebateDate(debateDate); got != day {
			t.Errorf("round trip of %q = %q", day, got)
		}
	}
	for _, malformed := range []string{"20/04/2022", "2022-02-30", "2022-04-20T21:00:00Z", "0001-01-01", "0022-04-20", "2202-04-20"} {
		if _, err := ParseDebateDate(malformed); err == nil {
			t.Errorf("ParseDebateDate(%q) succeeded, want an error", malformed)
		}
	}
}
