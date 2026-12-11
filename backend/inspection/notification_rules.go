package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"text/template"
	"time"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
)

func (s *store) CreateNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	return s.saveNotificationRule(ctx, input, false)
}

func (s *store) UpdateNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	return s.saveNotificationRule(ctx, input, true)
}

func (s *store) saveNotificationRule(ctx context.Context, input NotificationRule, update bool) (NotificationRule, error) {
	conditions, err := json.Marshal(input.Conditions)
	if err != nil {
		return NotificationRule{}, err
	}
	activeDays, err := json.Marshal(input.ActiveDays)
	if err != nil {
		return NotificationRule{}, err
	}
	activeDates, err := json.Marshal(input.ActiveDates)
	if err != nil {
		return NotificationRule{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationRule{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	if update {
		err = tx.QueryRow(ctx, `UPDATE inspection_notification_rules SET name=$3,status=$4,conditions=$5::jsonb,condition_match=$6,active_start=$7,active_end=$8,active_days=$9::jsonb,active_dates=$10::jsonb,priority=$11,subject_template=$12,body_template=$13,updated_by=NULLIF($14,'')::text,updated_at=now() WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL RETURNING id::text`, input.ID, input.ScopeID, input.Name, input.Status, conditions, input.ConditionMatch, input.ActiveStart, input.ActiveEnd, activeDays, activeDates, input.Priority, input.SubjectTemplate, input.BodyTemplate, authorization.ActorID(ctx)).Scan(&id)
	} else {
		err = tx.QueryRow(ctx, `INSERT INTO inspection_notification_rules(scope_id,name,status,conditions,condition_match,active_start,active_end,active_days,active_dates,priority,subject_template,body_template,created_by,updated_by) VALUES($1::text,$2,$3,$4::jsonb,$5,$6,$7,$8::jsonb,$9::jsonb,$10,$11,$12,NULLIF($13,'')::text,NULLIF($13,'')::text) RETURNING id::text`, input.ScopeID, input.Name, input.Status, conditions, input.ConditionMatch, input.ActiveStart, input.ActiveEnd, activeDays, activeDates, input.Priority, input.SubjectTemplate, input.BodyTemplate, authorization.ActorID(ctx)).Scan(&id)
	}
	if err != nil {
		return NotificationRule{}, mapError(err)
	}
	if update {
		if _, err = tx.Exec(ctx, `DELETE FROM inspection_notification_rule_channels WHERE rule_id=$1::text`, id); err != nil {
			return NotificationRule{}, err
		}
	}
	for _, channel := range input.ChannelTemplates {
		if _, err = tx.Exec(ctx, `INSERT INTO inspection_notification_rule_channels(rule_id,channel_id,subject_template,body_template,body_format) VALUES($1::text,$2::text,$3,$4,$5)`, id, channel.ChannelID, channel.SubjectTemplate, channel.BodyTemplate, channel.BodyFormat); err != nil {
			return NotificationRule{}, mapError(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return NotificationRule{}, err
	}
	input.ID = id
	actorID := authorization.ActorID(ctx)
	if update {
		input.UpdatedBy = actorID
	} else {
		input.CreatedBy = actorID
		input.UpdatedBy = actorID
	}
	return input, nil
}

func (s *store) ListNotificationRules(ctx context.Context, scopeID string) ([]NotificationRule, error) {
	rows, err := s.pool.Query(ctx, `SELECT rule.id::text,rule.scope_id::text,rule.name,rule.status,rule.conditions,rule.condition_match,rule.active_start,rule.active_end,rule.active_days,rule.active_dates,rule.priority,rule.subject_template,rule.body_template,COALESCE(rule.created_by,''),COALESCE(rule.updated_by,''),route.channel_id::text,route.subject_template,route.body_template,route.body_format
	FROM inspection_notification_rules rule LEFT JOIN inspection_notification_rule_channels route ON route.rule_id=rule.id
	WHERE rule.scope_id=$1::text AND rule.deleted_at IS NULL ORDER BY rule.priority DESC,rule.created_at,rule.id,route.channel_id`, scopeID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	items := []NotificationRule{}
	byID := make(map[string]int)
	for rows.Next() {
		var item NotificationRule
		var conditions, activeDays, activeDates []byte
		var channelID *string
		var subject, body, format *string
		if err = rows.Scan(&item.ID, &item.ScopeID, &item.Name, &item.Status, &conditions, &item.ConditionMatch, &item.ActiveStart, &item.ActiveEnd, &activeDays, &activeDates, &item.Priority, &item.SubjectTemplate, &item.BodyTemplate, &item.CreatedBy, &item.UpdatedBy, &channelID, &subject, &body, &format); err != nil {
			return nil, err
		}
		index, exists := byID[item.ID]
		if !exists {
			if err = json.Unmarshal(conditions, &item.Conditions); err != nil {
				return nil, err
			}
			if err = json.Unmarshal(activeDays, &item.ActiveDays); err != nil {
				return nil, err
			}
			if err = json.Unmarshal(activeDates, &item.ActiveDates); err != nil {
				return nil, err
			}
			items = append(items, item)
			index = len(items) - 1
			byID[item.ID] = index
		}
		if channelID != nil {
			var channel RuleChannelTemplate
			channel.ChannelID, channel.SubjectTemplate, channel.BodyTemplate, channel.BodyFormat = *channelID, *subject, *body, *format
			items[index].ChannelIDs = append(items[index].ChannelIDs, channel.ChannelID)
			items[index].ChannelTemplates = append(items[index].ChannelTemplates, channel)
		}
	}
	return items, rows.Err()
}

func (s *store) ListNotificationRecords(ctx context.Context, scopeID, ruleID string) ([]NotificationRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT notification.id::text,notification.run_id::text,notification.channel_id::text,channel.name,notification.status,notification.subject,notification.message,NULLIF(notification.error_message,''),notification.created_at,notification.completed_at FROM inspection_run_notifications notification JOIN notification_channels channel ON channel.id=notification.channel_id JOIN inspection_notification_rules rule ON rule.id=notification.rule_id WHERE notification.rule_id=$1::text AND resource_scope_contains($2::text,notification.scope_id) AND resource_scope_contains($2::text,rule.scope_id) ORDER BY notification.created_at DESC LIMIT 100`, ruleID, scopeID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	items := []NotificationRecord{}
	for rows.Next() {
		var item NotificationRecord
		if err := rows.Scan(&item.ID, &item.RunID, &item.ChannelID, &item.ChannelName, &item.Status, &item.Subject, &item.Message, &item.ErrorMessage, &item.CreatedAt, &item.CompletedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) DeleteNotificationRule(ctx context.Context, id, scopeID string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_notification_rules SET status='disabled',deleted_at=now(),updated_at=now() WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL`, id, scopeID)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

type notificationRuleScanner interface{ Scan(...any) error }

func scanNotificationRule(row notificationRuleScanner) (NotificationRule, error) {
	var item NotificationRule
	var conditions []byte
	var activeDays, activeDates []byte
	if err := row.Scan(&item.ID, &item.ScopeID, &item.Name, &item.Status, &conditions, &item.ConditionMatch, &item.ActiveStart, &item.ActiveEnd, &activeDays, &activeDates, &item.Priority, &item.SubjectTemplate, &item.BodyTemplate); err != nil {
		return NotificationRule{}, err
	}
	if err := json.Unmarshal(conditions, &item.Conditions); err != nil {
		return NotificationRule{}, err
	}
	if err := json.Unmarshal(activeDays, &item.ActiveDays); err != nil {
		return NotificationRule{}, err
	}
	if err := json.Unmarshal(activeDates, &item.ActiveDates); err != nil {
		return NotificationRule{}, err
	}
	return item, nil
}

func (s *store) matchNotificationRule(ctx context.Context, tx pgx.Tx, task Task, level string) (NotificationRule, []RuleChannelTemplate, string, error) {
	rows, err := tx.Query(ctx, `WITH RECURSIVE ancestors(scope_id,distance) AS (
		SELECT $1::text,0
		UNION ALL SELECT scope.parent_scope_id,ancestors.distance+1 FROM scopes scope JOIN ancestors ON scope.id=ancestors.scope_id WHERE scope.parent_scope_id IS NOT NULL
	) SELECT rule.id::text,rule.scope_id::text,rule.name,rule.status,rule.conditions,rule.condition_match,rule.active_start,rule.active_end,rule.active_days,rule.active_dates,rule.priority,rule.subject_template,rule.body_template,task_scope.scope_type,ancestors.distance
	FROM inspection_notification_rules rule JOIN ancestors ON ancestors.scope_id=rule.scope_id JOIN scopes task_scope ON task_scope.id=$1::text
	WHERE rule.status='active' AND rule.deleted_at IS NULL
	AND EXISTS (SELECT 1 FROM inspection_notification_rule_channels route JOIN notification_channels channel ON channel.id=route.channel_id WHERE route.rule_id=rule.id AND channel.status='active' AND channel.deleted_at IS NULL AND (channel.scope_id=$1::text OR (channel.share_with_children AND resource_scope_contains(channel.scope_id,$1::text))))
	ORDER BY jsonb_array_length(rule.conditions) DESC,ancestors.distance ASC,rule.priority DESC,rule.created_at,rule.id`, task.ScopeID)
	if err != nil {
		return NotificationRule{}, nil, "", mapError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var item NotificationRule
		var conditions []byte
		var activeDays, activeDates []byte
		var scopeType string
		var distance int
		if err = rows.Scan(&item.ID, &item.ScopeID, &item.Name, &item.Status, &conditions, &item.ConditionMatch, &item.ActiveStart, &item.ActiveEnd, &activeDays, &activeDates, &item.Priority, &item.SubjectTemplate, &item.BodyTemplate, &scopeType, &distance); err != nil {
			return NotificationRule{}, nil, "", err
		}
		if err = json.Unmarshal(conditions, &item.Conditions); err != nil {
			return NotificationRule{}, nil, "", err
		}
		if err = json.Unmarshal(activeDays, &item.ActiveDays); err != nil {
			return NotificationRule{}, nil, "", err
		}
		if err = json.Unmarshal(activeDates, &item.ActiveDates); err != nil {
			return NotificationRule{}, nil, "", err
		}
		if !ruleIsActiveAt(item, time.Now()) || !ruleMatches(item, task, level, scopeType) {
			continue
		}
		channelRows, queryErr := tx.Query(ctx, `SELECT route.channel_id::text,route.subject_template,route.body_template,route.body_format FROM inspection_notification_rule_channels route JOIN notification_channels channel ON channel.id=route.channel_id WHERE route.rule_id=$1::text AND channel.status='active' AND channel.deleted_at IS NULL AND (channel.scope_id=$2::text OR (channel.share_with_children AND resource_scope_contains(channel.scope_id,$2::text))) ORDER BY route.channel_id`, item.ID, task.ScopeID)
		if queryErr != nil {
			return NotificationRule{}, nil, "", mapError(queryErr)
		}
		for channelRows.Next() {
			var channel RuleChannelTemplate
			if err = channelRows.Scan(&channel.ChannelID, &channel.SubjectTemplate, &channel.BodyTemplate, &channel.BodyFormat); err != nil {
				channelRows.Close()
				return NotificationRule{}, nil, "", err
			}
			item.ChannelIDs = append(item.ChannelIDs, channel.ChannelID)
			item.ChannelTemplates = append(item.ChannelTemplates, channel)
		}
		channelRows.Close()
		if err = channelRows.Err(); err != nil {
			return NotificationRule{}, nil, "", err
		}
		return item, item.ChannelTemplates, scopeType, nil
	}
	return NotificationRule{}, nil, "", rows.Err()
}

func ruleMatches(rule NotificationRule, task Task, level, scopeType string) bool {
	if len(rule.Conditions) == 0 {
		return true
	}
	matched := false
	for index, condition := range rule.Conditions {
		value := level
		switch condition.Field {
		case "scope_type":
			value = scopeType
		case "task_label":
			value = task.Labels[condition.LabelKey]
		}
		conditionMatched := conditionMatches(value, condition)
		if index == 0 {
			matched = conditionMatched
		} else if condition.JoinWithPrevious == "all" || (condition.JoinWithPrevious == "" && rule.ConditionMatch == "all") {
			matched = matched && conditionMatched
		} else {
			matched = matched || conditionMatched
		}
	}
	return matched
}

func conditionMatches(actual string, condition RuleCondition) bool {
	matches := func(expected string) bool {
		switch condition.Operator {
		case "equals":
			return actual == expected
		case "not_equals":
			return actual != expected
		case "contains":
			return strings.Contains(actual, expected)
		case "not_contains":
			return !strings.Contains(actual, expected)
		case "prefix":
			return strings.HasPrefix(actual, expected)
		case "suffix":
			return strings.HasSuffix(actual, expected)
		default:
			return false
		}
	}
	if condition.ValueMatch == "all" {
		for _, value := range condition.Values {
			if !matches(value) {
				return false
			}
		}
		return true
	}
	for _, value := range condition.Values {
		if matches(value) {
			return true
		}
	}
	return false
}

func ruleIsActiveAt(rule NotificationRule, now time.Time) bool {
	now = now.In(time.Local)
	if len(rule.ActiveDays) > 0 {
		isWeekend := now.Weekday() == time.Saturday || now.Weekday() == time.Sunday
		today := now.Format("2006-01-02")
		isSpecialDate := false
		for _, date := range rule.ActiveDates {
			if date == today {
				isSpecialDate = true
				break
			}
		}
		dayMatches := false
		for _, day := range rule.ActiveDays {
			switch day {
			case "workday":
				dayMatches = dayMatches || (!isWeekend && !isSpecialDate)
			case "non_workday":
				dayMatches = dayMatches || isWeekend
			case "holiday", "specific_date":
				dayMatches = dayMatches || isSpecialDate
			}
		}
		if !dayMatches {
			return false
		}
	}
	if rule.ActiveStart == "" {
		return true
	}
	current := now.Hour()*60 + now.Minute()
	parse := func(value string) int {
		parsed, _ := time.Parse("15:04", value)
		return parsed.Hour()*60 + parsed.Minute()
	}
	start, end := parse(rule.ActiveStart), parse(rule.ActiveEnd)
	if start < end {
		return current >= start && current < end
	}
	return current >= start || current < end
}

type notificationTemplateScope struct {
	ID   string
	Type string
}

type notificationTemplateResult struct {
	Level                 string
	LevelLabel            string
	NotificationRequested bool
	Reason                string
	Content               string
	Partial               bool
	ErrorCode             string
	ErrorMessage          string
	ToolCallCount         int
	TotalTokens           int64
}

type notificationTemplateData struct {
	Task    Task
	Scope   notificationTemplateScope
	Run     Run
	Result  notificationTemplateResult
	Targets []string
	Alerts  []AlertInput
}

func validateNotificationTemplate(name, value string) error {
	_, err := template.New(name).Option("missingkey=error").Parse(normalizeNotificationTemplateSyntax(value))
	return err
}

func renderNotificationTemplate(rule NotificationRule, task Task, run Run, scopeType string, targets []string, alerts []AlertInput) (string, string) {
	levelLabel := map[string]string{ResultNormal: "正常", ResultReminder: "提醒", ResultWarning: "警告", ResultCritical: "严重"}[run.ResultLevel]
	if levelLabel == "" {
		levelLabel = run.ResultLevel
	}
	data := notificationTemplateData{Task: task, Scope: notificationTemplateScope{ID: task.ScopeID, Type: scopeType}, Run: run, Result: notificationTemplateResult{Level: run.ResultLevel, LevelLabel: levelLabel, NotificationRequested: run.NotificationRequested, Reason: run.NotificationReason, Content: run.ReportMarkdown, Partial: run.Partial, ErrorCode: run.ErrorCode, ErrorMessage: run.ErrorMessage, ToolCallCount: run.ToolCallCount, TotalTokens: run.TotalTokens}, Targets: targets, Alerts: alerts}
	subject, subjectErr := executeNotificationTemplate("subject", rule.SubjectTemplate, data)
	message, messageErr := executeNotificationTemplate("body", rule.BodyTemplate, data)
	if subjectErr != nil || strings.TrimSpace(subject) == "" {
		subject = "OpsSeek 巡检 · " + task.Name + " · " + levelLabel
	}
	if messageErr != nil || strings.TrimSpace(message) == "" {
		message = notificationMessage(run, task)
	}
	return subject, message
}

func executeNotificationTemplate(name, value string, data notificationTemplateData) (string, error) {
	template, err := template.New(name).Option("missingkey=error").Parse(normalizeNotificationTemplateSyntax(value))
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	if err = template.Execute(&output, data); err != nil {
		return "", err
	}
	return output.String(), nil
}

func normalizeNotificationTemplateSyntax(value string) string {
	return strings.NewReplacer(
		"{{task.name}}", "{{ .Task.Name }}",
		"{{task.scope}}", "{{ .Scope.ID }}",
		"{{result.level}}", "{{ .Result.LevelLabel }}",
		"{{result.reason}}", "{{ .Result.Reason }}",
		"{{run.status}}", "{{ .Run.Status }}",
		"{{report}}", "{{ .Result.Content }}",
	).Replace(value)
}
