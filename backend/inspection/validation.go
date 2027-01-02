package inspection

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

func normalizeTask(input Task) (Task, error) {
	input.ID, input.ScopeID, input.Name = strings.TrimSpace(input.ID), strings.TrimSpace(input.ScopeID), strings.TrimSpace(input.Name)
	input.Cron, input.Status = strings.TrimSpace(input.Cron), strings.TrimSpace(input.Status)
	input.ProviderID, input.ModelName = strings.TrimSpace(input.ProviderID), strings.TrimSpace(input.ModelName)
	if (input.ProviderID == "") != (input.ModelName == "") {
		return Task{}, invalid("巡检渠道和模型必须同时指定或同时清空")
	}
	input.ExpertID, input.ExpertGroupID = strings.TrimSpace(input.ExpertID), strings.TrimSpace(input.ExpertGroupID)
	if input.ExpertID != "" && input.ExpertGroupID != "" {
		return Task{}, invalid("expert_id and expert_group_id are mutually exclusive")
	}
	if input.ScopeID == "" || input.Name == "" || len([]rune(input.Name)) > 200 {
		return Task{}, invalid("task scope_id and name are required; name must not exceed 200 characters")
	}
	if input.Status == "" {
		input.Status = TaskActive
	}
	if input.Status != TaskDraft && input.ModelName == "" {
		return Task{}, invalid("请选择巡检模型")
	}
	if input.Status != TaskDraft && input.Cron == "" {
		return Task{}, invalid("请设置定时计划")
	}
	if input.Cron != "" {
		if _, err := nextInspectionRun(input.Cron, time.Now()); err != nil {
			return Task{}, err
		}
	}
	if input.Status != TaskActive && input.Status != TaskDisabled && input.Status != TaskDraft {
		return Task{}, invalid("task status must be draft, active or disabled")
	}
	input.TargetResourceIDs = distinctIDs(input.TargetResourceIDs)
	input.TargetScopeIDs = distinctIDs(input.TargetScopeIDs)
	var err error
	if input.Labels, err = normalizeLabels(input.Labels, false); err != nil {
		return Task{}, err
	}
	input.TargetApplicationIDs = distinctIDs(input.TargetApplicationIDs)
	if input.Status != TaskDraft && len(input.TargetScopeIDs) == 0 && len(input.TargetResourceIDs) == 0 && len(input.TargetApplicationIDs) == 0 {
		return Task{}, invalid("请至少选择一个团队、项目、应用或资源作为巡检目标")
	}
	input.Description = strings.TrimSpace(input.Description)
	input.SkillID = strings.TrimSpace(input.SkillID)
	if len([]rune(input.Description)) > 20000 {
		return Task{}, invalid("task description must not exceed 20000 characters")
	}
	if input.Status != TaskDraft && input.Description == "" && input.SkillID == "" && input.ExpertID == "" && input.ExpertGroupID == "" {
		return Task{}, invalid("task requires a description, skill, expert or expert group")
	}
	if input.TimeoutSeconds < 1 || input.TimeoutSeconds > 3600 {
		return Task{}, invalid("task timeout must be between 1 second and 1 hour")
	}
	if input.Collaboration == 0 {
		input.Collaboration = 2
	}
	if input.Collaboration < 1 || input.Collaboration > 5 {
		return Task{}, invalid("协同倾向必须为 1 至 5 档")
	}
	if input.Retries < 0 || input.Retries > 10 || input.MaxToolCalls < 1 || input.MaxToolCalls > 100 || input.MaxTokens < 1000 || input.MaxTokens > 1000000 {
		return Task{}, invalid("task retries or budget is out of range; token budget must be between 1000 and 1000000")
	}
	return input, nil
}

func normalizeLabels(values map[string]string, allowKeyOnly bool) (map[string]string, error) {
	if len(values) == 0 {
		return map[string]string{}, nil
	}
	if len(values) > 64 {
		return nil, invalid("labels must not exceed 64 entries")
	}
	normalized := make(map[string]string, len(values))
	for key, value := range values {
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key == "" || len([]rune(key)) > 120 || len([]rune(value)) > 500 {
			return nil, invalid("label keys must contain 1 to 120 characters and values at most 500 characters")
		}
		if !allowKeyOnly && value == "" {
			return nil, invalid("label values must be non-empty")
		}
		if _, exists := normalized[key]; exists {
			return nil, invalid("duplicate label key")
		}
		normalized[key] = value
	}
	return normalized, nil
}

func normalizeNotificationRule(input NotificationRule) (NotificationRule, error) {
	input.ID, input.ScopeID, input.Name = strings.TrimSpace(input.ID), strings.TrimSpace(input.ScopeID), strings.TrimSpace(input.Name)
	input.Status = strings.TrimSpace(input.Status)
	input.ValidFrom = strings.TrimSpace(input.ValidFrom)
	input.ValidUntil = strings.TrimSpace(input.ValidUntil)
	for _, value := range []string{input.ValidFrom, input.ValidUntil} {
		if value == "" {
			continue
		}
		if day, err := time.Parse(time.DateOnly, value); err != nil || day.Year() < 1 {
			return NotificationRule{}, invalid("有效期限应为有效的 YYYY-MM-DD 日期")
		}
	}
	if input.ValidUntil != "" && input.ValidFrom > input.ValidUntil {
		return NotificationRule{}, invalid("有效期限的结束日期不能早于开始日期")
	}

	if input.ScopeID == "" || input.Name == "" || len([]rune(input.Name)) > 120 {
		return NotificationRule{}, invalid("rule scope_id and name are required; name must not exceed 120 characters")
	}
	if input.Status == "" {
		input.Status = "active"
	}
	if input.Status != "active" && input.Status != "disabled" {
		return NotificationRule{}, invalid("rule status is invalid")
	}
	labels, err := normalizeLabels(input.Labels, true)
	if err != nil {
		return NotificationRule{}, err
	}
	input.Labels = labels
	if input.Conditions == nil {
		input.Conditions = []RuleCondition{}
	}
	active := input.activeSchedule()
	if err := active.normalize(false); err != nil {
		return NotificationRule{}, err
	}
	input.ActiveDays, input.ActiveDates = active.Days, active.Dates
	input.ActiveDayNumbers, input.ActiveRanges = active.DayNumbers, active.Ranges
	if err := input.ExceptionSchedule.normalize(true); err != nil {
		return NotificationRule{}, err
	}
	if len(input.Conditions) > 16 {
		return NotificationRule{}, invalid("rule must not exceed 16 conditions")
	}
	for i := range input.Conditions {

		condition, err := normalizeRuleCondition(input.Conditions[i])
		if err != nil {
			return NotificationRule{}, err
		}
		input.Conditions[i] = condition
	}
	if len(input.Targets) < 1 || len(input.Targets) > 32 {
		return NotificationRule{}, invalid("请配置 1 至 32 个通知目标")
	}
	for i := range input.Targets {
		channel := &input.Targets[i]
		channel.ChannelID = strings.TrimSpace(channel.ChannelID)
		channel.SubjectTemplate = strings.TrimSpace(channel.SubjectTemplate)
		channel.BodyTemplate = strings.TrimSpace(channel.BodyTemplate)
		channel.BodyFormat = strings.TrimSpace(channel.BodyFormat)
		if channel.SubjectTemplate == "" || channel.BodyTemplate == "" {
			return NotificationRule{}, invalid("标题和正文不能为空")
		}
		channel.Tags, err = normalizeNotificationTags(channel.Tags)
		if err != nil {
			return NotificationRule{}, err
		}
		channel.Recipients = distinctIDs(channel.Recipients)
		if len(channel.Recipients) > 64 {
			return NotificationRule{}, invalid("每个通知目标最多配置 64 个通知对象")
		}
		if channel.BodyFormat == "" {
			channel.BodyFormat = "markdown"
		}
		if channel.BodyFormat != "plain" && channel.BodyFormat != "markdown" && channel.BodyFormat != "html" {
			return NotificationRule{}, invalid("notification body format must be plain, markdown, or html")
		}
		if channel.ChannelID == "" || len([]rune(channel.SubjectTemplate)) > 500 || len([]rune(channel.BodyTemplate)) > 20000 {
			return NotificationRule{}, invalid("rule channel template is invalid")
		}
		if err := validateNotificationTemplate("subject", channel.SubjectTemplate); err != nil {
			return NotificationRule{}, invalid("通知标题模板无效，请检查字段与 Go 模板语法")
		}
		if err := validateNotificationTemplate(channel.BodyFormat, channel.BodyTemplate); err != nil {
			return NotificationRule{}, invalid("通知内容模板无效，请检查字段与 Go 模板语法")
		}
	}

	return input, nil
}

func normalizeNotificationTags(tags map[string]string) (map[string]string, error) {
	if len(tags) > 32 {
		return nil, invalid("每个通知目标最多配置 32 个通知标签")
	}
	normalized := make(map[string]string, len(tags))
	for key, value := range tags {
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key == "" || value == "" || strings.ContainsAny(key+value, "\r\n\x00") ||
			(!strings.Contains(key, "{{") && strings.ContainsAny(key, ":：")) {
			return nil, invalid("通知标签必须为单行 key:value，键和值不能为空")
		}
		if len([]rune(key)) > 200 || len([]rune(value)) > 2000 {
			return nil, invalid("通知标签键最多 200 字符，值最多 2000 字符")
		}
		if _, exists := normalized[key]; exists {
			return nil, invalid("通知标签键重复")
		}
		if err := validateNotificationTemplate("tag", key); err != nil {
			return nil, invalid("通知标签键模板无效，请检查字段与 Go 模板语法")
		}
		if err := validateNotificationTemplate("tag", value); err != nil {
			return nil, invalid("通知标签值模板无效，请检查字段与 Go 模板语法")
		}
		normalized[key] = value
	}
	return normalized, nil
}

func normalizeRuleCondition(input RuleCondition) (RuleCondition, error) {
	input.Field, input.LabelKey, input.Operator, input.ValueMatch, input.JoinWithPrevious = strings.TrimSpace(input.Field), strings.TrimSpace(input.LabelKey), strings.TrimSpace(input.Operator), strings.TrimSpace(input.ValueMatch), strings.TrimSpace(input.JoinWithPrevious)
	if input.JoinWithPrevious == "" {
		input.JoinWithPrevious = "all"
	}
	if input.JoinWithPrevious != "all" && input.JoinWithPrevious != "any" {
		return RuleCondition{}, invalid("rule condition relation is invalid")
	}
	if _, ok := (Event{}).fields()[input.Field]; !ok || input.Field == "trigger" || input.Field == "status" {
		return RuleCondition{}, invalid("rule condition field is invalid")
	}
	if input.Field == "labels" && len([]rune(input.LabelKey)) > 120 {
		return RuleCondition{}, invalid("label key exceeds length limit")
	}
	if input.Field != "labels" {
		input.LabelKey = ""
	}
	operators := []string{"equals", "not_equals", "contains", "not_contains", "prefix", "suffix"}
	if input.Field == "duration" {
		operators = []string{"equals", "not_equals", "gt", "gte", "lt", "lte"}
	}
	if !slices.Contains(operators, input.Operator) {
		return RuleCondition{}, invalid("rule condition operator is invalid")
	}
	input.Values = distinctIDs(input.Values)
	if len(input.Values) == 0 || len(input.Values) > 32 {
		return RuleCondition{}, invalid("rule condition requires 1 to 32 values")
	}
	for _, value := range input.Values {
		if len([]rune(value)) > 500 {
			return RuleCondition{}, invalid("rule condition value exceeds length limit")
		}
		if input.Field == "duration" {
			if _, err := strconv.ParseUint(value, 10, 63); err != nil {
				return RuleCondition{}, invalid("duration must be non-negative milliseconds")
			}
		}
		if input.Operator != "equals" && input.Operator != "not_equals" {
			continue
		}
		if input.Field == "scope" && value != "platform" && value != "team" && value != "project" {
			return RuleCondition{}, invalid("scope condition value is invalid")
		}
		if input.Field == "level" && !ValidResultLevel(value) {
			return RuleCondition{}, invalid("level condition value is invalid")
		}
	}
	if input.ValueMatch == "" {
		if input.Operator == "not_equals" || input.Operator == "not_contains" {
			input.ValueMatch = "all"
		} else {
			input.ValueMatch = "any"
		}
	}
	if input.ValueMatch != "all" && input.ValueMatch != "any" {
		return RuleCondition{}, invalid("rule condition value_match is invalid")
	}
	return input, nil
}

func ValidResultLevel(value string) bool {
	return value == ResultInfo || value == ResultNotice || value == ResultWarning || value == ResultCritical
}
