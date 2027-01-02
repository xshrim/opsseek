package inspection

import (
	"encoding/json"

	"testing"
	"time"
)

func ruleMatches(rule NotificationRule, event Event) bool {
	return matchesFields(rule, event.TaskLabels, event.fields())
}
func TestRuleConditionsUseExplicitValueAndConditionRelations(t *testing.T) {
	rule := NotificationRule{Conditions: []RuleCondition{
		{Field: "scope", Operator: "equals", Values: []string{"project", "team"}, ValueMatch: "any"},
		{Field: "labels", LabelKey: "env", Operator: "not_equals", Values: []string{"dev", "test"}, ValueMatch: "all"},
		{Field: "level", Operator: "equals", Values: []string{ResultWarning, ResultCritical}, ValueMatch: "any"},
	}}
	if !ruleMatches(rule, Event{TaskLabels: map[string]string{"env": "prod"}, Level: ResultWarning, Scope: "project"}) {
		t.Fatal("expected rule to match")
	}
	if ruleMatches(rule, Event{TaskLabels: map[string]string{"env": "dev"}, Level: ResultWarning, Scope: "project"}) {
		t.Fatal("negative condition should reject matching value")
	}
}

func TestRuleConditionsCanMixAndAndOr(t *testing.T) {
	rule := NotificationRule{Conditions: []RuleCondition{
		{Field: "level", Operator: "equals", Values: []string{ResultCritical}, ValueMatch: "any"},
		{JoinWithPrevious: "any", Field: "scope", Operator: "equals", Values: []string{"project"}, ValueMatch: "any"},
		{JoinWithPrevious: "all", Field: "labels", LabelKey: "env", Operator: "equals", Values: []string{"prod"}, ValueMatch: "any"},
	}}
	if !ruleMatches(rule, Event{TaskLabels: map[string]string{"env": "prod"}, Level: ResultWarning, Scope: "project"}) {
		t.Fatal("expected (critical OR project) AND prod to match")
	}
	if ruleMatches(rule, Event{TaskLabels: map[string]string{"env": "dev"}, Level: ResultWarning, Scope: "project"}) {
		t.Fatal("expected AND-connected label condition to reject dev")
	}
}

func TestRuleActiveCalendarUsesRuntimeLocalDate(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	rule := NotificationRule{ActiveDays: []string{"specific_date"}, ActiveDates: []string{"2026-10-01"}}
	if !ruleIsActiveAtLocation(rule, time.Date(2026, 10, 1, 4, 0, 0, 0, time.UTC), location) {
		t.Fatal("expected holiday date in runtime timezone to match")
	}
	if ruleIsActiveAtLocation(rule, time.Date(2026, 10, 2, 4, 0, 0, 0, time.UTC), location) {
		t.Fatal("unexpected match outside configured holiday date")
	}
}

func TestRuleActiveWindowSupportsCrossMidnight(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	rule := NotificationRule{ActiveDays: []string{"everyday"}, ActiveRanges: []NotificationTimeRange{{Start: "22:00", End: "06:00"}}}
	if !ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 15, 0, 0, 0, time.UTC), location) || !ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC), location) || ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC), location) {
		t.Fatal("cross-midnight active window mismatch")
	}
}

func TestRuleActiveWindowSupportsMultipleRanges(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	rule := NotificationRule{
		ActiveDays: []string{"everyday"},
		ActiveRanges: []NotificationTimeRange{
			{Start: "09:00", End: "12:00"},
			{Start: "13:00", End: "18:00"},
		},
	}
	if !ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC), location) {
		t.Fatal("expected first range to match")
	}
	if !ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC), location) {
		t.Fatal("expected second range to match")
	}
	if ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC), location) {
		t.Fatal("unexpected match between ranges")
	}
}

func TestEventTemplateFields(t *testing.T) {
	event := Event{TaskName: "统计", ID: "e", TaskID: "t", ScopeID: "s", ActorID: "user-1", Actor: "张三", Scope: "team", ProjectID: "pid", Project: "proj", TeamID: "gid", Team: "team", ScopeName: "运维", Trigger: "schedule", Status: "succeeded", Duration: 1200, Level: "info", TaskLabels: map[string]string{"b": "2", "a": "1"}, Content: "{{level}} <b>", Unchecked: []string{"日志"}}
	event.Evidence, event.Knowledge, event.Reason = "连接数 30", "数据库手册", "低于阈值"
	raw, _ := json.Marshal(event)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 23 || len(fields) != len(event.fields()) {
		t.Fatal("template and event field counts differ")
	}
	for key := range fields {
		c, err := normalizeRuleCondition(RuleCondition{Field: key, Operator: "equals", Values: []string{event.fields()[key]}})
		if key == "status" || key == "trigger" {
			if err == nil {
				t.Fatal(key)
			}
		} else if err != nil || !ruleMatches(NotificationRule{Conditions: []RuleCondition{c}}, event) {
			t.Fatalf("field %s: %v", key, err)
		}
		if validateNotificationTemplate("body", "{{."+key+"}}") != nil {
			t.Fatalf("missing %s", key)
		}
	}
	for _, v := range []string{"{{notify}}", "{{reason}}", "{{task_revision}}", "{{task_name}}", "{{unknown}}", "{{.Task.Name}}", "{{level"} {
		if validateNotificationTemplate("body", v) == nil {
			t.Fatal(v)
		}
	}
	subject, body, _, err := (&store{}).renderNotificationTemplate(NotificationTarget{SubjectTemplate: "{{ .task }} {{.level}} {{.uid}} {{.actor}}", BodyTemplate: "{{.content}} {{.labels}} {{.unchecked}}", BodyFormat: "html"}, templateData(event, event.fields()))
	if err != nil {
		t.Fatal(err)
	}
	if subject != "统计 info user-1 张三" || body != "{{level}} &lt;b&gt; a=1, b=2 - 日志" {
		t.Fatal(subject, body)
	}
}

func TestDurationComparison(t *testing.T) {
	for _, tc := range []struct {
		op, value string
		want      bool
	}{{"gt", "900", true}, {"lt", "999", false}, {"gte", "1000", true}, {"lte", "1000", true}} {
		c, err := normalizeRuleCondition(RuleCondition{Field: "duration", Operator: tc.op, Values: []string{tc.value}})
		if err != nil || ruleMatches(NotificationRule{Conditions: []RuleCondition{c}}, Event{Duration: 1000}) != tc.want {
			t.Fatal(tc, err)
		}
	}
	for _, v := range []string{"-1", "10ms", "1.5"} {
		if _, err := normalizeRuleCondition(RuleCondition{Field: "duration", Operator: "gt", Values: []string{v}}); err == nil {
			t.Fatal(v)
		}
	}
}
func TestSpecificNightAndTargetResolution(t *testing.T) {
	r := NotificationRule{ActiveDays: []string{"specific_date"}, ActiveDates: []string{"2026-12-30"}, ActiveRanges: []NotificationTimeRange{{Start: "22:00", End: "02:00"}}}
	for _, d := range []int{30, 31} {
		if ruleIsActiveAtLocation(r, time.Date(2026, 12, d, 1, 0, 0, 0, time.UTC), time.UTC) != (d == 31) {
			t.Fatal(d)
		}
	}
	c := contacts{"@technical": {{email: "alice@example.com"}, {email: "bob@example.com"}}}
	v, missing := c.resolve(NotificationTarget{ChannelKind: "mail", Recipients: []string{"@technical", "alice@example.com", "@team"}})
	if len(v) != 2 || len(missing) != 1 {
		t.Fatal(v, missing)
	}
}

func ruleIsActiveAtLocation(rule NotificationRule, now time.Time, location *time.Location) bool {
	return ruleScheduleReason(rule, now, location) == ""
}

func TestNotificationTargetTags(t *testing.T) {
	event := Event{TaskName: "api", Level: "warning", TaskLabels: map[string]string{"env": "prod"}}
	tags, err := normalizeNotificationTags(map[string]string{
		" region ": " east ",
		`{{ $env := .labels.env }}{{printf "%s-%s" $env .task}}`: `{{if eq .level "warning"}}warn:{{.level}}{{else}}ok{{end}}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	target := NotificationTarget{SubjectTemplate: "title", BodyTemplate: "body", Tags: tags}
	store := &store{}
	_, body, rendered, err := store.renderNotificationTemplate(target, templateData(event, event.fields()))
	if err != nil || body != "body" || rendered["prod-api"] != "warn:warning" || rendered["region"] != "east" {
		t.Fatal(body, rendered, err)
	}
	original := NotificationRule{Targets: []NotificationTarget{target}}
	target.Tags = map[string]string{"region": "west"}
	if sameDeliverySettings(original, NotificationRule{Targets: []NotificationTarget{target}}) {
		t.Fatal("tag change must update the delivery settings")
	}
	for _, tags := range []map[string]string{
		{"key": ""}, {" ": "v"}, {"foo:bar": "v"}, {"key": "v", " key ": "v2"},
		{"{{.unknown}}": "v"}, {"key": "{{.unknown}}"}, {"key": "{{if}}"},
	} {
		if _, err := normalizeNotificationTags(tags); !IsInvalid(err) {
			t.Fatal("accepted invalid tag", tags)
		}
	}
	for _, tags := range []map[string]string{
		{"{{.project}}": "v"}, {"{{.task}}": "v", "api": "other"}, {"{{.task}}": "{{.labels.missing}}"},
		{"{{.task}}": "{{.project}}"}, {"{{printf \"a\\nb\"}}": "v"},
	} {
		target.Tags = tags
		if _, _, _, err := store.renderNotificationTemplate(target, templateData(event, event.fields())); err == nil {
			t.Fatal("accepted invalid rendered tags", tags)
		}
	}
}

func TestTextNotificationTags(t *testing.T) {
	job := NotificationJob{Tags: map[string]string{"b": "<tag>", "a": "prod"}, Message: "body"}
	if got := taggedMessage(job); got != "a: prod\nb: <tag>\n\nbody" {
		t.Fatal(got)
	}
	job.BodyFormat = "html"
	if got := taggedMessage(job); got != "<pre>a: prod\nb: &lt;tag&gt;</pre>body" {
		t.Fatal(got)
	}
}
