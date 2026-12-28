package inspection

import (
	"github.com/robfig/cron/v3"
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
	if input.Status != TaskDraft && input.Cron == "" {
		return Task{}, invalid("task cron is required")
	}
	if input.Cron != "" {
		if _, err := cron.ParseStandard(input.Cron); err != nil {
			return Task{}, invalid("task cron is invalid")
		}
	}
	if input.Status != TaskActive && input.Status != TaskDisabled && input.Status != TaskDraft {
		return Task{}, invalid("task status must be draft, active or disabled")
	}
	input.TargetResourceIDs = distinctIDs(input.TargetResourceIDs)
	input.TargetScopeIDs = distinctIDs(input.TargetScopeIDs)
	var err error
	if input.TargetLabels, err = normalizeLabels(input.TargetLabels); err != nil {
		return Task{}, err
	}
	if input.Labels, err = normalizeLabels(input.Labels); err != nil {
		return Task{}, err
	}
	input.TargetApplicationIDs = distinctIDs(input.TargetApplicationIDs)
	if input.Status != TaskDraft && len(input.TargetScopeIDs) == 0 && len(input.TargetResourceIDs) == 0 && len(input.TargetApplicationIDs) == 0 && len(input.TargetLabels) == 0 {
		return Task{}, invalid("task requires team, project, resource, application or label targets")
	}
	input.Description = strings.TrimSpace(input.Description)
	input.SkillID = strings.TrimSpace(input.SkillID)
	if len([]rune(input.Description)) > 20000 {
		return Task{}, invalid("task description must not exceed 20000 characters")
	}
	if input.Status != TaskDraft && input.Description == "" && input.SkillID == "" && input.ExpertID == "" && input.ExpertGroupID == "" {
		return Task{}, invalid("task requires a description, skill, expert or expert group")
	}
	if input.Timeout <= 0 || input.Timeout > time.Hour {
		return Task{}, invalid("task timeout must be between 1 second and 1 hour")
	}
	input.TimeoutSeconds = int(input.Timeout / time.Second)
	if input.Retries < 0 || input.Retries > 10 || input.MaxToolCalls < 1 || input.MaxToolCalls > 100 || input.MaxTokens < 1000 || input.MaxTokens > 1000000 {
		return Task{}, invalid("task retries or budget is out of range; token budget must be between 1000 and 1000000")
	}
	if input.Status != TaskDraft && input.MaxToolCalls < len(input.TargetResourceIDs) {
		return Task{}, invalid("工具预算不能低于所选资源数")
	}
	return input, nil
}

func normalizeLabels(values map[string]string) (map[string]string, error) {
	if len(values) == 0 {
		return map[string]string{}, nil
	}
	if len(values) > 64 {
		return nil, invalid("labels must not exceed 64 entries")
	}
	normalized := make(map[string]string, len(values))
	for key, value := range values {
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key == "" || value == "" || len([]rune(key)) > 120 || len([]rune(value)) > 500 {
			return nil, invalid("label keys and values must be non-empty and within length limits")
		}
		normalized[key] = value
	}
	return normalized, nil
}

func normalizeNotificationRule(input NotificationRule) (NotificationRule, error) {
	input.ID, input.ScopeID, input.Name = strings.TrimSpace(input.ID), strings.TrimSpace(input.ScopeID), strings.TrimSpace(input.Name)
	input.Status, input.ConditionMatch = strings.TrimSpace(input.Status), strings.TrimSpace(input.ConditionMatch)
	input.ActiveStart, input.ActiveEnd = strings.TrimSpace(input.ActiveStart), strings.TrimSpace(input.ActiveEnd)
	input.SubjectTemplate, input.BodyTemplate = strings.TrimSpace(input.SubjectTemplate), strings.TrimSpace(input.BodyTemplate)
	if input.ScopeID == "" || input.Name == "" || len([]rune(input.Name)) > 120 {
		return NotificationRule{}, invalid("rule scope_id and name are required; name must not exceed 120 characters")
	}
	if input.Status == "" {
		input.Status = "active"
	}
	if input.Status != "active" && input.Status != "disabled" {
		return NotificationRule{}, invalid("rule status is invalid")
	}
	if input.ConditionMatch == "" {
		input.ConditionMatch = "all"
	}
	if input.ConditionMatch != "all" && input.ConditionMatch != "any" {
		return NotificationRule{}, invalid("rule condition_match is invalid")
	}
	input.ActiveDays = distinctIDs(input.ActiveDays)
	input.ActiveDates = distinctIDs(input.ActiveDates)
	for _, day := range input.ActiveDays {
		if day != "workday" && day != "non_workday" && day != "holiday" && day != "specific_date" {
			return NotificationRule{}, invalid("rule active day is invalid")
		}
	}
	for _, date := range input.ActiveDates {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return NotificationRule{}, invalid("rule active date must use YYYY-MM-DD")
		}
	}
	if (input.ActiveStart == "") != (input.ActiveEnd == "") {
		return NotificationRule{}, invalid("rule active_start and active_end must be set together")
	}
	if input.ActiveStart != "" {
		if _, err := time.Parse("15:04", input.ActiveStart); err != nil {
			return NotificationRule{}, invalid("rule active_start is invalid")
		}
		if _, err := time.Parse("15:04", input.ActiveEnd); err != nil {
			return NotificationRule{}, invalid("rule active_end is invalid")
		}
		if input.ActiveStart == input.ActiveEnd {
			return NotificationRule{}, invalid("rule active_start and active_end must differ")
		}
	}
	if len(input.Conditions) > 16 {
		return NotificationRule{}, invalid("rule must not exceed 16 conditions")
	}
	for i := range input.Conditions {
		if input.Conditions[i].JoinWithPrevious == "" {
			input.Conditions[i].JoinWithPrevious = input.ConditionMatch
		}
		condition, err := normalizeRuleCondition(input.Conditions[i])
		if err != nil {
			return NotificationRule{}, err
		}
		input.Conditions[i] = condition
	}
	if input.SubjectTemplate == "" {
		input.SubjectTemplate = "OpsSeek 巡检 · {{ .Task.Name }} · {{ .Result.LevelLabel }}"
	}
	if input.BodyTemplate == "" {
		input.BodyTemplate = "# {{ .Task.Name }}\n\n结果级别：{{ .Result.LevelLabel }}\n\n{{ .Result.Reason }}\n\n{{ .Result.Content }}"
	}
	input.ChannelIDs = distinctIDs(input.ChannelIDs)
	if len(input.ChannelTemplates) == 0 {
		for _, channelID := range input.ChannelIDs {
			input.ChannelTemplates = append(input.ChannelTemplates, RuleChannelTemplate{
				ChannelID: channelID, SubjectTemplate: input.SubjectTemplate,
				BodyTemplate: input.BodyTemplate, BodyFormat: "markdown",
			})
		}
	}
	channelIDs := make([]string, 0, len(input.ChannelTemplates))
	for i := range input.ChannelTemplates {
		channel := &input.ChannelTemplates[i]
		channel.ChannelID = strings.TrimSpace(channel.ChannelID)
		channel.SubjectTemplate = strings.TrimSpace(channel.SubjectTemplate)
		channel.BodyTemplate = strings.TrimSpace(channel.BodyTemplate)
		channel.BodyFormat = strings.TrimSpace(channel.BodyFormat)
		if channel.SubjectTemplate == "" {
			channel.SubjectTemplate = input.SubjectTemplate
		}
		if channel.BodyTemplate == "" {
			channel.BodyTemplate = input.BodyTemplate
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
			return NotificationRule{}, invalid("rule subject template is invalid")
		}
		if err := validateNotificationTemplate("body", channel.BodyTemplate); err != nil {
			return NotificationRule{}, invalid("rule body template is invalid")
		}
		channelIDs = append(channelIDs, channel.ChannelID)
	}
	input.ChannelIDs = distinctIDs(channelIDs)
	if len(input.ChannelIDs) == 0 {
		return NotificationRule{}, invalid("rule requires at least one notification channel")
	}
	if input.Priority < -1000 || input.Priority > 1000 {
		return NotificationRule{}, invalid("rule priority must be between -1000 and 1000")
	}
	if input.SubjectTemplate == "" {
		input.SubjectTemplate = "OpsSeek 巡检 · {{ .Task.Name }} · {{ .Result.LevelLabel }}"
	}
	if input.BodyTemplate == "" {
		input.BodyTemplate = "# {{ .Task.Name }}\n\n结果级别：{{ .Result.LevelLabel }}\n\n{{ .Result.Reason }}\n\n{{ .Result.Content }}"
	}
	if len([]rune(input.SubjectTemplate)) > 500 || len([]rune(input.BodyTemplate)) > 20000 {
		return NotificationRule{}, invalid("rule template exceeds length limit")
	}
	if err := validateNotificationTemplate("subject", input.SubjectTemplate); err != nil {
		return NotificationRule{}, invalid("rule subject_template is invalid")
	}
	if err := validateNotificationTemplate("body", input.BodyTemplate); err != nil {
		return NotificationRule{}, invalid("rule body_template is invalid")
	}
	return input, nil
}

func normalizeRuleCondition(input RuleCondition) (RuleCondition, error) {
	input.Field, input.LabelKey, input.Operator, input.ValueMatch, input.JoinWithPrevious = strings.TrimSpace(input.Field), strings.TrimSpace(input.LabelKey), strings.TrimSpace(input.Operator), strings.TrimSpace(input.ValueMatch), strings.TrimSpace(input.JoinWithPrevious)
	if input.JoinWithPrevious == "" {
		input.JoinWithPrevious = "all"
	}
	if input.JoinWithPrevious != "all" && input.JoinWithPrevious != "any" {
		return RuleCondition{}, invalid("rule condition relation is invalid")
	}
	if input.Field != "scope_type" && input.Field != "result_level" && input.Field != "task_label" {
		return RuleCondition{}, invalid("rule condition field is invalid")
	}
	if input.Field == "task_label" && (input.LabelKey == "" || len([]rune(input.LabelKey)) > 120) {
		return RuleCondition{}, invalid("task_label conditions require a label key")
	}
	if input.Field != "task_label" {
		input.LabelKey = ""
	}
	if input.Operator != "equals" && input.Operator != "not_equals" && input.Operator != "contains" && input.Operator != "not_contains" && input.Operator != "prefix" && input.Operator != "suffix" {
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
		if input.Field == "scope_type" && value != "platform" && value != "team" && value != "project" {
			return RuleCondition{}, invalid("scope_type condition value is invalid")
		}
		if input.Field == "result_level" && !validResultLevel(value) {
			return RuleCondition{}, invalid("result_level condition value is invalid")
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

func validResultLevel(value string) bool {
	return value == ResultNormal || value == ResultNotice || value == ResultWarning || value == ResultCritical
}
