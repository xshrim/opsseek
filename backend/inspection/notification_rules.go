package inspection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/pagination"
)

func (s *store) CreateNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	return s.saveNotificationRule(ctx, input, false)
}

func (s *store) UpdateNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	return s.saveNotificationRule(ctx, input, true)
}

// Keep the delivery timestamp and target rows intact on administrative edits.
func (s *store) UpdateNotificationRuleMetadata(ctx context.Context, rule NotificationRule) (NotificationRule, error) {
	rule.UpdatedBy = authorization.ActorID(ctx)
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_notification_rules SET name=$3,labels=$4,updated_by=NULLIF($5,''),updated_at=now(),revision=revision+1
 WHERE scope_id=$1 AND id=$2 AND deleted_at IS NULL AND revision=$6`, rule.ScopeID, rule.ID, rule.Name, rule.Labels, rule.UpdatedBy, rule.Revision)
	if err != nil {
		return NotificationRule{}, mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return NotificationRule{}, ErrConflict
	}
	rule.Revision++
	rule.TargetCount = len(rule.Targets)
	return rule, nil
}

func (s *store) saveNotificationRule(ctx context.Context, input NotificationRule, update bool) (NotificationRule, error) {
	if input.Labels == nil {
		input.Labels = map[string]string{}
	}
	if input.ActiveRanges == nil {
		input.ActiveRanges = []NotificationTimeRange{}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationRule{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	args := []any{input.ScopeID, input.Name, input.Status, input.Conditions,
		input.ActiveDays, input.ActiveDates, input.ActiveRanges, authorization.ActorID(ctx), input.ActiveDayNumbers, input.ExceptionSchedule, input.Labels, input.ValidUntil, input.ValidFrom}
	query := `INSERT INTO inspection_notification_rules(scope_id,name,status,conditions,active_days,active_dates,active_ranges,created_by,updated_by,active_day_numbers,exception_schedule,labels,valid_until,valid_from)
 VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),NULLIF($8,''),coalesce($9::integer[],'{}'),$10,$11,NULLIF($12::text,'')::date,NULLIF($13::text,'')::date) RETURNING id,revision`
	if update {
		query = `UPDATE inspection_notification_rules SET revision=revision+1,name=$2,status=$3,conditions=$4,active_days=$5,active_dates=$6,active_ranges=$7,updated_by=NULLIF($8,''),
 active_day_numbers=coalesce($9::integer[],'{}'),exception_schedule=$10,labels=$11,valid_until=NULLIF($12::text,'')::date,valid_from=NULLIF($13::text,'')::date,updated_at=now(),delivery_updated_at=clock_timestamp()
 WHERE scope_id=$1 AND id=$14 AND revision=$15 AND deleted_at IS NULL RETURNING id,revision`
		args = append(args, input.ID, input.Revision)
	}
	err = tx.QueryRow(ctx, query, args...).Scan(&id, &input.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationRule{}, ErrConflict
	}
	if err != nil {
		return NotificationRule{}, mapError(err)
	}
	if update {
		if _, err = tx.Exec(ctx, `DELETE FROM inspection_notification_rule_channels WHERE rule_id=$1::text`, id); err != nil {
			return NotificationRule{}, err
		}
	}
	for i, channel := range input.Targets {
		if channel.Tags == nil {
			channel.Tags = map[string]string{}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO inspection_notification_rule_channels(rule_id,channel_id,subject_template,body_template,body_format,position,enabled,recipients,tags)
 SELECT $1,id,$3,$4,$5,$6,$7,coalesce($8::text[],'{}'),$10 FROM notification_channels ch
 WHERE id=$2 AND status='active' AND deleted_at IS NULL AND notification_channel_allows(ch,$9) FOR SHARE`,
			id, channel.ChannelID, channel.SubjectTemplate, channel.BodyTemplate, channel.BodyFormat, i+1, channel.Enabled, channel.Recipients, input.ScopeID, channel.Tags)
		if err != nil {
			return NotificationRule{}, mapError(err)
		}
		if tag.RowsAffected() != 1 {
			return NotificationRule{}, ErrConflict
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return NotificationRule{}, err
	}
	input.ID = id
	input.TargetCount = len(input.Targets)
	actorID := authorization.ActorID(ctx)
	if update {
		input.UpdatedBy = actorID
	} else {
		input.CreatedBy = actorID
		input.UpdatedBy = actorID
	}
	return input, nil
}

func (s *store) GetNotificationRule(ctx context.Context, scopeID, id string) (NotificationRule, error) {
	rows, err := s.pool.Query(ctx, ruleSelect+" WHERE rule.deleted_at IS NULL AND rule.scope_id=$1 AND rule.id=$2 ORDER BY route.position", scopeID, id)
	if err != nil {
		return NotificationRule{}, mapError(err)
	}
	defer rows.Close()
	items, err := scanNotificationRules(rows)
	if err != nil {
		return NotificationRule{}, err
	}
	if len(items) == 0 {
		return NotificationRule{}, ErrNotFound
	}
	return items[0], nil
}

const ruleSelect = "SELECT false, " + ruleFields
const ruleFields = `rule.id::text,rule.scope_id::text,rule.name,rule.status,rule.labels,rule.conditions,rule.revision,rule.active_days,rule.active_dates,rule.active_ranges,rule.active_day_numbers,rule.exception_schedule,COALESCE(to_char(rule.valid_from,'YYYY-MM-DD'),''),COALESCE(to_char(rule.valid_until,'YYYY-MM-DD'),''),COALESCE(rule.created_by,''),COALESCE(rule.updated_by,''),route.channel_id::text,route.subject_template,route.body_template,route.body_format,route.enabled,route.recipients,route.tags,ch.kind FROM inspection_notification_rules rule LEFT JOIN inspection_notification_rule_channels route ON route.rule_id=rule.id LEFT JOIN notification_channels ch ON ch.id=route.channel_id`

func (s *store) ListNotificationRulesPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[NotificationRule], error) {
	paged := page != 0 || pageSize != 0
	if paged && (page < 1 || pageSize < 1 || pageSize > 200) {
		return Page[NotificationRule]{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	cte, allowed := visibleNotificationScopes(ctx)
	where := ` FROM inspection_notification_rules rule JOIN notification_scopes ns ON ns.id=rule.scope_id WHERE rule.deleted_at IS NULL`
	args := []any{scopeID, allowed}
	terms := strings.Fields(query)
	if len(terms) > 0 {
		manage, _ := authorization.CapabilityFilterFromContext(ctx, authorization.NotificationRuleManage)
		args = append(args, manage.ScopeIDs)
	}
	for _, term := range terms {
		args = append(args, "%"+term+"%")
		position := fmt.Sprint(len(args))
		where += fmt.Sprintf(` AND (rule.name ILIKE $%[1]s OR rule.status ILIKE $%[1]s OR rule.conditions::text ILIKE $%[1]s
 OR EXISTS (SELECT 1 FROM jsonb_each_text(rule.labels) AS label WHERE concat_ws('=',label.key,NULLIF(label.value,'')) ILIKE $%[1]s)`, position)
		// Template matches must not disclose hidden targets through search.
		where += fmt.Sprintf(` OR (NOT ns.inherited AND ($2::text[] IS NULL OR rule.scope_id=ANY($3::text[]))
 AND EXISTS (SELECT 1 FROM inspection_notification_rule_channels c WHERE c.rule_id=rule.id AND (c.subject_template ILIKE $%[1]s OR c.body_template ILIKE $%[1]s))))`, position)
	}
	var total int64
	if err := s.pool.QueryRow(ctx, cte+`SELECT count(*)`+where, args...).Scan(&total); err != nil {
		return Page[NotificationRule]{}, mapError(err)
	}
	// Limit rules before joining routes so a page never splits a rule.
	selected := "SELECT rule.id,ns.inherited" + where + " ORDER BY rule.created_at,rule.id"
	if paged {
		selected += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
		args = append(args, pageSize, (page-1)*pageSize)
	}
	queryText := cte + "SELECT selected.inherited, " + ruleFields + " JOIN (" + selected + ") selected ON selected.id=rule.id ORDER BY rule.created_at,rule.id,route.position"
	rows, err := s.pool.Query(ctx, queryText, args...)
	if err != nil {
		return Page[NotificationRule]{}, mapError(err)
	}
	defer rows.Close()
	items, err := scanNotificationRules(rows)
	if err != nil {
		return Page[NotificationRule]{}, err
	}
	if page == 0 {
		page, pageSize = 1, len(items)
	}
	return Page[NotificationRule]{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}

func scanNotificationRules(rows pgx.Rows) ([]NotificationRule, error) {
	items := []NotificationRule{}
	byID := make(map[string]int)
	for rows.Next() {
		var item NotificationRule
		var conditions, activeDays, activeDates, activeRanges []byte
		var channelID *string
		var subject, body, format, kind *string
		var enabled *bool
		var recipients []string
		var tags map[string]string
		if err := rows.Scan(&item.Inherited, &item.ID, &item.ScopeID, &item.Name, &item.Status, &item.Labels, &conditions, &item.Revision, &activeDays, &activeDates, &activeRanges, &item.ActiveDayNumbers, &item.ExceptionSchedule, &item.ValidFrom, &item.ValidUntil, &item.CreatedBy, &item.UpdatedBy, &channelID, &subject, &body, &format, &enabled, &recipients, &tags, &kind); err != nil {
			return nil, err
		}
		index, exists := byID[item.ID]
		if !exists {
			if err := json.Unmarshal(conditions, &item.Conditions); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(activeDays, &item.ActiveDays); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(activeDates, &item.ActiveDates); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(activeRanges, &item.ActiveRanges); err != nil {
				return nil, err
			}
			items = append(items, item)
			index = len(items) - 1
			byID[item.ID] = index
		}
		if channelID != nil {
			channel := NotificationTarget{Enabled: *enabled, Recipients: recipients, Tags: tags, ChannelKind: *kind}
			channel.ChannelID, channel.SubjectTemplate, channel.BodyTemplate, channel.BodyFormat = *channelID, *subject, *body, *format

			items[index].Targets = append(items[index].Targets, channel)
		}
	}
	return items, rows.Err()
}

func (s *store) ListNotificationRecordsPage(ctx context.Context, scopeID, ruleID string, limit int, cursor *pagination.Position) ([]NotificationRecord, bool, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	beforeCreatedAt, beforeID := cursor.Values()
	cte, allowed := visibleNotificationScopes(ctx)
	report, _ := authorization.CapabilityFilterFromContext(ctx, authorization.InspectionManage)
	retry, _ := authorization.CapabilityFilterFromContext(ctx, authorization.NotificationRetry)
	query := cte + `SELECT n.id,n.run_id,n.scope_id,n.channel_id,coalesce(nullif(n.channel_name,''),ch.name),n.status,
 CASE WHEN n.scope_id=ANY($7::text[]) THEN n.subject ELSE '' END,
 CASE WHEN n.scope_id=ANY($7::text[]) THEN n.message ELSE '' END,
 n.error_message,n.created_at,n.completed_at,
 CASE WHEN n.scope_id=ANY($8::text[]) AND ` + retryEligible + ` THEN n.attempt ELSE 0 END
 FROM inspection_run_notifications n JOIN notification_channels ch ON ch.id=n.channel_id
 JOIN inspection_notification_rules r ON r.id=n.rule_id
 WHERE n.rule_id=$3 AND n.scope_id IN (SELECT id FROM visible_scopes)
 AND r.scope_id IN (SELECT id FROM notification_scopes)
 AND ($4::timestamptz IS NULL OR (n.created_at,n.id)<($4::timestamptz,$5::text))
 ORDER BY n.created_at DESC,n.id DESC LIMIT $6`
	args := []any{scopeID, allowed, ruleID, beforeCreatedAt, beforeID, limit + 1, report.ScopeIDs, retry.ScopeIDs}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, false, mapError(err)
	}
	defer rows.Close()
	items := []NotificationRecord{}
	for rows.Next() {
		var item NotificationRecord
		if err := rows.Scan(&item.ID, &item.RunID, &item.ScopeID, &item.ChannelID, &item.ChannelName, &item.Status, &item.Subject, &item.Message, &item.ErrorMessage, &item.CreatedAt, &item.CompletedAt, &item.RetryAttempt); err != nil {
			return nil, false, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	return items, hasMore, nil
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

func matchNotificationRules(ctx context.Context, tx pgx.Tx, event Event, fields map[string]string) ([]string, string, error) {
	// Match lightweight rule metadata before fetching templates and recipients.
	// Repeatable-read dispatch keeps the two queries on the same rule version.
	rows, err := tx.Query(ctx, `SELECT id,conditions,active_days,active_dates,active_ranges,active_day_numbers,
 exception_schedule,coalesce(to_char(valid_from,'YYYY-MM-DD'),''),coalesce(to_char(valid_until,'YYYY-MM-DD'),''),
 delivery_updated_at<=$2 FROM inspection_notification_rules
 WHERE status='active' AND deleted_at IS NULL AND created_at<=$2 AND resource_scope_contains(scope_id,$1) ORDER BY id`, event.ScopeID, event.CreatedAt)
	if err != nil {
		return nil, "", mapError(err)
	}
	defer rows.Close()
	const noRules = "没有适用的已启用通知规则。"
	reason := noRules
	var ids []string
	for rows.Next() {
		var rule NotificationRule
		var unchanged bool
		if err := rows.Scan(&rule.ID, &rule.Conditions, &rule.ActiveDays, &rule.ActiveDates, &rule.ActiveRanges, &rule.ActiveDayNumbers,
			&rule.ExceptionSchedule, &rule.ValidFrom, &rule.ValidUntil, &unchanged); err != nil {
			return nil, "", err
		}
		if !unchanged {
			reason = "事件创建后通知规则已变更，未使用新配置补发。"
			continue
		}
		if !matchesFields(rule, event.TaskLabels, fields) {
			if reason == noRules {
				reason = "事件未匹配任何通知规则的条件。"
			}
			continue
		}
		if skipped := ruleScheduleReason(rule, event.CreatedAt, time.Local); skipped != "" {
			reason = skipped
			continue
		}
		ids = append(ids, rule.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if len(ids) == 0 {
		return nil, reason, nil
	}
	return ids, "", nil
}

func matchesFields(rule NotificationRule, labels map[string]string, fields map[string]string) bool {
	if len(rule.Conditions) == 0 {
		return true
	}

	matched := false
	for index, condition := range rule.Conditions {
		value, ok := fields[condition.Field]
		if !ok {
			return false
		}
		if condition.Field == "labels" && condition.LabelKey != "" {
			value = labels[condition.LabelKey]
		}
		conditionMatched := conditionMatches(value, condition)
		if index == 0 {
			matched = conditionMatched
		} else if condition.JoinWithPrevious != "any" {
			matched = matched && conditionMatched
		} else {
			matched = matched || conditionMatched
		}
	}
	return matched
}

func conditionMatches(actual string, condition RuleCondition) bool {
	matches := func(expected string) bool {
		if condition.Field == "duration" {
			a, err := strconv.ParseUint(actual, 10, 63)
			b, other := strconv.ParseUint(expected, 10, 63)
			if err != nil || other != nil {
				return false
			}
			switch condition.Operator {
			case "gt":
				return a > b
			case "gte":
				return a >= b
			case "lt":
				return a < b
			case "lte":
				return a <= b
			case "equals":
				return a == b
			case "not_equals":
				return a != b
			default:
				return false
			}
		}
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

func (e Event) fields() map[string]string {
	labels := make([]string, 0, len(e.TaskLabels))
	for key, value := range e.TaskLabels {
		labels = append(labels, key+"="+value)
	}
	slices.Sort(labels)
	unchecked := "无"
	if len(e.Unchecked) > 0 {
		unchecked = "- " + strings.Join(e.Unchecked, "\n- ")
	}
	return map[string]string{
		"id": e.ID, "tid": e.TaskID, "task": e.TaskName, "labels": strings.Join(labels, ", "),
		"pid": e.ProjectID, "project": e.Project, "gid": e.TeamID, "team": e.Team,
		"sid": e.ScopeID, "scope": e.Scope, "sname": e.ScopeName, "trigger": e.Trigger, "uid": e.ActorID, "actor": e.Actor,
		"ctime": e.CreatedAt.Format(time.RFC3339Nano), "duration": strconv.FormatInt(e.Duration, 10), "status": e.Status,
		"level": e.Level, "unchecked": unchecked, "content": e.Content,
		"evidence": e.Evidence, "knowledge": e.Knowledge, "reason": e.Reason,
	}
}

func (s *store) DisableNotificationRule(ctx context.Context, scopeID, id string, revision int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_notification_rules SET revision=revision+1,status='disabled',updated_at=now(),delivery_updated_at=clock_timestamp(),updated_by=NULLIF($3,'')
 WHERE id=$1 AND scope_id=$2 AND deleted_at IS NULL AND revision=$4`, id, scopeID, authorization.ActorID(ctx), revision)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
