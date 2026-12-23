package inspection

import (
	"strings"
	"testing"
	"time"
)

func TestRuleConditionsUseExplicitValueAndConditionRelations(t *testing.T) {
	rule := NotificationRule{ConditionMatch: "all", Conditions: []RuleCondition{
		{Field: "scope_type", Operator: "equals", Values: []string{"project", "team"}, ValueMatch: "any"},
		{Field: "task_label", LabelKey: "env", Operator: "not_equals", Values: []string{"dev", "test"}, ValueMatch: "all"},
		{Field: "result_level", Operator: "equals", Values: []string{ResultWarning, ResultCritical}, ValueMatch: "any"},
	}}
	if !ruleMatches(rule, Task{Labels: map[string]string{"env": "prod"}}, ResultWarning, "project") {
		t.Fatal("expected rule to match")
	}
	if ruleMatches(rule, Task{Labels: map[string]string{"env": "dev"}}, ResultWarning, "project") {
		t.Fatal("negative condition should reject matching value")
	}
}

func TestTaskNotificationContentIsLiteral(t *testing.T) {
	subject, body := renderNotificationTemplate(NotificationRule{SubjectTemplate: "{{result.level}}", BodyTemplate: "{{report}}"}, Task{}, Run{ResultLevel: ResultNormal, NotificationLevel: ResultNotice, ReportMarkdown: "完整日报", NotificationContent: "在线 3 台 {{report}}"}, "", nil, nil)
	if subject != "提示" || body != "在线 3 台 {{report}}" {
		t.Fatalf("notification: %q %q", subject, body)
	}
}

func TestRuleConditionsCanMixAndAndOr(t *testing.T) {
	rule := NotificationRule{Conditions: []RuleCondition{
		{Field: "result_level", Operator: "equals", Values: []string{ResultCritical}, ValueMatch: "any"},
		{JoinWithPrevious: "any", Field: "scope_type", Operator: "equals", Values: []string{"project"}, ValueMatch: "any"},
		{JoinWithPrevious: "all", Field: "task_label", LabelKey: "env", Operator: "equals", Values: []string{"prod"}, ValueMatch: "any"},
	}}
	if !ruleMatches(rule, Task{Labels: map[string]string{"env": "prod"}}, ResultWarning, "project") {
		t.Fatal("expected (critical OR project) AND prod to match")
	}
	if ruleMatches(rule, Task{Labels: map[string]string{"env": "dev"}}, ResultWarning, "project") {
		t.Fatal("expected AND-connected label condition to reject dev")
	}
}

func TestRuleActiveCalendarUsesRuntimeLocalDate(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	rule := NotificationRule{ActiveDays: []string{"holiday"}, ActiveDates: []string{"2026-10-01"}}
	if !ruleIsActiveAtLocation(rule, time.Date(2026, 10, 1, 4, 0, 0, 0, time.UTC), location) {
		t.Fatal("expected holiday date in runtime timezone to match")
	}
	if ruleIsActiveAtLocation(rule, time.Date(2026, 10, 2, 4, 0, 0, 0, time.UTC), location) {
		t.Fatal("unexpected match outside configured holiday date")
	}
}

func TestRuleActiveWindowSupportsCrossMidnight(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	rule := NotificationRule{ActiveStart: "22:00", ActiveEnd: "06:00"}
	if !ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 15, 0, 0, 0, time.UTC), location) || !ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC), location) || ruleIsActiveAtLocation(rule, time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC), location) {
		t.Fatal("cross-midnight active window mismatch")
	}
}

func TestNotificationTemplateSupportsVariablesConditionsAndLoops(t *testing.T) {
	rule := NotificationRule{
		SubjectTemplate: "{{ .Task.Name }} / {{ .Result.LevelLabel }} / {{ .Scope.Type }}",
		BodyTemplate:    "{{ if eq .Result.Level \"critical\" }}立即处理{{ end }}\n{{ range .Events }}[{{ .Level }}] {{ .Title }}\n{{ end }}{{ .Result.Content }}",
	}
	run := Run{Status: RunFailed, ResultLevel: ResultCritical, ReportMarkdown: "数据库不可用", NotificationReason: "连接失败", WindowStart: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	subject, body := renderNotificationTemplate(rule, Task{Name: "数据库巡检", ScopeID: "project-1"}, run, "project", []string{"resource-1"}, []EventInput{{Level: ResultCritical, Title: "数据库不可用"}})
	if subject != "数据库巡检 / 严重 / project" {
		t.Fatalf("subject = %q", subject)
	}
	for _, expected := range []string{"立即处理", "[critical] 数据库不可用", "数据库不可用"} {
		if !strings.Contains(body, expected) {
			t.Fatalf("body %q does not contain %q", body, expected)
		}
	}
}

func TestNotificationTemplateRejectsInvalidSyntax(t *testing.T) {
	if err := validateNotificationTemplate("body", "{{ if .Result.Level }}"); err == nil {
		t.Fatal("invalid template syntax accepted")
	}
}

func TestNotificationTemplateSupportsPreviousPlaceholders(t *testing.T) {
	if err := validateNotificationTemplate("body", "{{task.name}} {{result.level}} {{report}}"); err != nil {
		t.Fatalf("previous template syntax rejected: %v", err)
	}
}
