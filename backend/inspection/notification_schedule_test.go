package inspection

import (
	"slices"
	"testing"
	"time"
)

func TestNotificationWeeklyAndMonthlyExclusions(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*3600)
	week := NotificationRule{
		ActiveDays: []string{"weekly"}, ActiveDayNumbers: []int{1, 5, 7},
		ActiveRanges:      []NotificationTimeRange{{Start: "22:00", End: "03:00"}},
		ExceptionSchedule: NotificationSchedule{Days: []string{"monthly"}, DayNumbers: []int{1, 31}, Ranges: []NotificationTimeRange{{Start: "23:00", End: "01:00"}}},
	}
	check := func(rule NotificationRule, date string, want bool) {
		t.Helper()
		now, err := time.ParseInLocation("2006-01-02 15:04", date, location)
		if err != nil {
			t.Fatal(err)
		}
		if ruleIsActiveAtLocation(rule, now.UTC(), location) != want {
			t.Fatalf("%s: want active=%t", date, want)
		}
	}
	check(week, "2027-01-01 21:59", false)
	check(week, "2027-01-01 22:00", true)
	check(week, "2027-01-01 23:00", false)
	check(week, "2027-01-02 00:59", false)
	check(week, "2027-01-02 01:00", true)
	check(week, "2027-01-02 03:00", false)
	check(week, "2027-01-02 22:30", false)
	check(week, "2027-01-03 22:30", true)
	check(week, "2027-01-04 22:30", true)
	week.ExceptionSchedule = NotificationSchedule{Days: []string{"specific_date"}, Dates: []string{"2027-01-02"}}
	check(week, "2027-01-02 02:00", false)
	check(week, "2027-01-01 23:00", true)
	month := NotificationRule{ActiveDays: []string{"monthly"}, ActiveDayNumbers: []int{29, 31}}
	check(month, "2027-02-28 12:00", false)
	check(month, "2027-03-01 12:00", false)
	check(month, "2028-02-29 12:00", true)
	check(month, "2028-04-30 12:00", false)
	check(month, "2028-05-31 12:00", true)
	month.ExceptionSchedule = NotificationSchedule{Days: []string{"weekly"}, DayNumbers: []int{3}}
	check(month, "2028-05-31 12:00", false)
}

func TestNotificationScheduleValidation(t *testing.T) {
	for _, schedule := range []NotificationSchedule{
		{Days: []string{"weekly"}}, {Days: []string{"monthly"}}, {Days: []string{"weekly"}, DayNumbers: []int{0, 1}},
		{Days: []string{"weekly"}, DayNumbers: []int{8}}, {Days: []string{"monthly"}, DayNumbers: []int{32}},
		{Days: []string{"weekly", "monthly"}, DayNumbers: []int{1}},
		{Days: []string{"specific_date"}, Dates: []string{"2027-02-29"}},
		{Days: []string{"everyday"}, Ranges: []NotificationTimeRange{{Start: "09:00", End: "09:00"}}},
		{Ranges: []NotificationTimeRange{{Start: "10:00", End: "11:00"}}},
	} {
		if err := schedule.normalize(true); err == nil {
			t.Fatalf("expected invalid schedule %+v", schedule)
		}
	}
	schedule := NotificationSchedule{Days: []string{"weekly"}, DayNumbers: []int{7, 2, 7}}
	if err := schedule.normalize(false); err != nil || !slices.Equal(schedule.DayNumbers, []int{2, 7}) {
		t.Fatal(schedule, err)
	}
}

func TestNotificationRuleValidUntil(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*3600)
	rule := NotificationRule{ScopeID: "team", Name: "night", ValidUntil: "2028-02-29", ActiveDays: []string{"everyday"},
		ActiveRanges: []NotificationTimeRange{{Start: "22:00", End: "06:00"}},
		Targets:      []NotificationTarget{{ChannelID: "channel", Enabled: true, SubjectTemplate: "report", BodyTemplate: "message"}}}
	if _, err := normalizeNotificationRule(rule); err != nil {
		t.Fatal(err)
	}
	midnight := time.Date(2028, 3, 1, 0, 0, 0, 0, zone).UTC()
	if !ruleIsActiveAtLocation(rule, midnight.Add(-time.Second), zone) || ruleIsActiveAtLocation(rule, midnight, zone) {
		t.Fatal("expected cutoff at local midnight following the last valid day")
	}
	if changed := (NotificationRulePatch{}).apply(rule); !sameDeliverySettings(rule, changed) {
		t.Fatal("omitting valid_until changed the rule")
	}
	cleared := (NotificationRulePatch{ValidUntil: new(string)}).apply(rule)
	if sameDeliverySettings(rule, cleared) || !ruleIsActiveAtLocation(cleared, midnight, zone) {
		t.Fatal("clearing the cutoff should restore overnight matching")
	}
	for _, invalidDate := range []string{"0000-01-01", "2027-02-29", "2027-1-1", "2027-03-15T00:00:00Z"} {
		rule.ValidUntil = invalidDate
		if _, err := normalizeNotificationRule(rule); err == nil {
			t.Errorf("accepted invalid date %q", invalidDate)
		}
	}
}

func TestNotificationRuleValidityPeriod(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*3600)
	first := time.Date(2028, 2, 29, 0, 0, 0, 0, zone).UTC()
	base := NotificationRule{ScopeID: "team", Name: "range", ActiveDays: []string{"everyday"}, Targets: []NotificationTarget{{ChannelID: "channel", Enabled: true, SubjectTemplate: "report", BodyTemplate: "message"}}}
	for _, tc := range []struct {
		until string
		days  int
	}{
		{"2028-02-29", 1}, {"2028-03-02", 3},
	} {
		rule := base
		rule.ValidFrom, rule.ValidUntil = "2028-02-29", tc.until
		if _, err := normalizeNotificationRule(rule); err != nil {
			t.Fatal(err)
		}
		after := first.AddDate(0, 0, tc.days)
		if ruleIsActiveAtLocation(rule, first.Add(-time.Second), zone) || !ruleIsActiveAtLocation(rule, first, zone) || !ruleIsActiveAtLocation(rule, after.Add(-time.Second), zone) || ruleIsActiveAtLocation(rule, after, zone) {
			t.Fatalf("incorrect local bounds for %s to %s", rule.ValidFrom, rule.ValidUntil)
		}
		previous := (NotificationRulePatch{ValidFrom: new(string)}).apply(rule)
		if sameDeliverySettings(rule, previous) || !ruleIsActiveAtLocation(previous, first.Add(-time.Second), zone) {
			t.Fatal("removing the start date must preserve the legacy cutoff")
		}
	}
	open := base
	open.ValidFrom = "2028-02-29"
	if _, err := normalizeNotificationRule(open); err != nil {
		t.Fatal(err)
	}
	if ruleIsActiveAtLocation(open, first.Add(-time.Nanosecond), zone) ||
		!ruleIsActiveAtLocation(open, first, zone) || !ruleIsActiveAtLocation(open, first.AddDate(20, 0, 0), zone) {
		t.Fatal("start-only validity should include the first local midnight and have no end")
	}
	for _, dates := range [][2]string{{"2027-02-29", "2028-02-29"}, {"2028-03-01", "2028-02-29"}, {"2027-02-29", ""}} {
		base.ValidFrom, base.ValidUntil = dates[0], dates[1]
		if _, err := normalizeNotificationRule(base); err == nil {
			t.Errorf("accepted invalid period %v", dates)
		}
	}
}
