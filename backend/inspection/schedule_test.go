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

func TestPreviewScheduleUsesScheduledMinutes(t *testing.T) {
	after := time.Date(2026, 1, 30, 9, 30, 32, 0, time.Local)
	for _, tc := range []struct {
		expression string
		want       [3]string
	}{
		{"@hourly", [3]string{"01-30 10:00", "01-30 11:00", "01-30 12:00"}},
		{"* * * * *", [3]string{"01-30 09:31", "01-30 09:32", "01-30 09:33"}},
		{"30 9 * * 1-5", [3]string{"02-02 09:30", "02-03 09:30", "02-04 09:30"}},
		{"0 8 31 * *", [3]string{"01-31 08:00", "03-31 08:00", "05-31 08:00"}},
	} {
		times, err := PreviewSchedule(tc.expression, after.UTC())
		if err != nil {
			t.Fatal(err)
		}
		for i, run := range times {
			if run.Location() != time.Local || run.Format("01-02 15:04") != tc.want[i] || run.Second() != 0 {
				t.Errorf("%q run %d = %v, want %s", tc.expression, i, run, tc.want[i])
			}
		}
	}
}

func TestInspectionScheduleInterval(t *testing.T) {
	after := time.Date(2026, 1, 30, 9, 30, 32, 0, time.Local)
	times, err := PreviewSchedule("@every 15m", after)
	if err != nil || !times[2].Equal(after.Add(45*time.Minute)) {
		t.Fatalf("interval preview=%v err=%v", times, err)
	}
}

func TestInspectionScheduleRejectsInvalidPlans(t *testing.T) {
	for _, spec := range []string{"* * * * * *", "@every 10s", "@every 90s", "60 * * * *", "0 0 31 2 *", "0 0 * * 7", "TZ=UTC"} {
		if _, err := PreviewSchedule(spec, time.Now()); !IsInvalid(err) {
			t.Errorf("preview accepted %q: %v", spec, err)
		}
		if _, err := nextInspectionRun(spec, time.Now()); !IsInvalid(err) {
			t.Errorf("scheduler accepted %q: %v", spec, err)
		}
	}
}
