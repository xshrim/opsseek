package inspection

import (
	"testing"
	"time"
)

func TestNextInspectionRunUsesLocalTime(t *testing.T) {
	after := time.Date(2026, 12, 18, 9, 30, 0, 0, time.Local)
	next, err := nextInspectionRun("*/15 * * * *", after)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 18, 9, 45, 0, 0, time.Local)
	if !next.Equal(want) || next.Location() != time.Local {
		t.Fatalf("next run = %s, want %s local time", next, want)
	}
}
