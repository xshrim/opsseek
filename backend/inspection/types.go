// Package inspection owns scheduled, read-only AI inspection tasks.
package inspection

import (
	"slices"
	"time"

	"opsseek/backend/notification"
	"opsseek/backend/pagination"
)

type Page[T any] = pagination.PageEnvelope[T]

const (
	TaskDraft    = "draft"
	TaskActive   = "active"
	TaskDisabled = "disabled"

	RunQueued    = "queued"
	RunRunning   = "running"
	RunSucceeded = "succeeded"
	RunFailed    = "failed"
	RunCancelled = "cancelled"

	ResultNormal   = "normal"
	ResultNotice   = "notice"
	ResultWarning  = "warning"
	ResultCritical = "critical"
)

// MaxResultLevel preserves the highest inspection result level across batches and attempts.
func MaxResultLevel(left, right string) string {
	levels := []string{ResultNormal, ResultNotice, ResultWarning, ResultCritical}
	if slices.Index(levels, right) > slices.Index(levels, left) {
		return right
	}
	return left
}

type RunFilter struct {
	TaskID string
	IDs    []string
}

// Task defines a scheduled AI inspection. Description is optional, but when
// present it is the highest-priority business instruction for the execution.
type TaskPatch struct {
	Status               *string            `json:"status"`
	ScopeID              string             `json:"scope_id"`
	Name                 *string            `json:"name"`
	Description          *string            `json:"description"`
	Cron                 *string            `json:"cron"`
	ProviderID           *string            `json:"provider_id"`
	ModelName            *string            `json:"model_name"`
	TargetScopeIDs       *[]string          `json:"target_scope_ids"`
	TargetResourceIDs    *[]string          `json:"target_resource_ids"`
	TargetApplicationIDs *[]string          `json:"target_application_ids"`
	ExpertID             *string            `json:"expert_id"`
	ExpertVersionID      *string            `json:"expert_version_id"`
	ExpertGroupID        *string            `json:"expert_group_id"`
	ExpertGroupVersionID *string            `json:"expert_group_version_id"`
	SkillID              *string            `json:"skill_id"`
	SkillVersionID       *string            `json:"skill_version_id"`
	TargetLabels         *map[string]string `json:"target_labels"`
	Labels               *map[string]string `json:"labels"`
	TimeoutSeconds       *int               `json:"timeout_seconds"`
	Retries              *int               `json:"retries"`
	MaxToolCalls         *int               `json:"max_tool_calls"`
	MaxTokens            *int64             `json:"max_tokens"`
}

func (p TaskPatch) apply(v Task) Task {
	if p.Status != nil {
		v.Status = *p.Status
	}
	if p.Name != nil {
		v.Name = *p.Name
	}
	if p.Description != nil {
		v.Description = *p.Description
	}
	if p.Cron != nil {
		v.Cron = *p.Cron
	}
	if p.ProviderID != nil {
		v.ProviderID = *p.ProviderID
	}
	if p.ModelName != nil {
		v.ModelName = *p.ModelName
	}
	if p.TargetScopeIDs != nil {
		v.TargetScopeIDs = *p.TargetScopeIDs
	}
	if p.TargetResourceIDs != nil {
		v.TargetResourceIDs = *p.TargetResourceIDs
	}
	if p.TargetApplicationIDs != nil {
		v.TargetApplicationIDs = *p.TargetApplicationIDs
	}
	if p.ExpertID != nil {
		v.ExpertID = *p.ExpertID
	}
	if p.ExpertVersionID != nil {
		v.ExpertVersionID = *p.ExpertVersionID
	}
	if p.ExpertGroupID != nil {
		v.ExpertGroupID = *p.ExpertGroupID
	}
	if p.ExpertGroupVersionID != nil {
		v.ExpertGroupVersionID = *p.ExpertGroupVersionID
	}
	if p.SkillID != nil {
		v.SkillID = *p.SkillID
	}
	if p.SkillVersionID != nil {
		v.SkillVersionID = *p.SkillVersionID
	}
	if p.TargetLabels != nil {
		v.TargetLabels = *p.TargetLabels
	}
	if p.Labels != nil {
		v.Labels = *p.Labels
	}
	if p.TimeoutSeconds != nil {
		v.TimeoutSeconds = *p.TimeoutSeconds
	}
	if p.Retries != nil {
		v.Retries = *p.Retries
	}
	if p.MaxToolCalls != nil {
		v.MaxToolCalls = *p.MaxToolCalls
	}
	if p.MaxTokens != nil {
		v.MaxTokens = *p.MaxTokens
	}
	if p.TimeoutSeconds != nil {
		v.Timeout = time.Duration(*p.TimeoutSeconds) * time.Second
	}
	return v
}

type Task struct {
	ID                   string            `json:"id"`
	ScopeID              string            `json:"scope_id"`
	Name                 string            `json:"name"`
	Description          string            `json:"description,omitempty"`
	Cron                 string            `json:"cron"`
	ProviderID           string            `json:"provider_id,omitempty"`
	ModelName            string            `json:"model_name,omitempty"`
	Status               string            `json:"status"`
	TargetScopeIDs       []string          `json:"target_scope_ids"`
	TargetResourceIDs    []string          `json:"target_resource_ids"`
	TargetApplicationIDs []string          `json:"target_application_ids"`
	TargetLabels         map[string]string `json:"target_labels"`
	Labels               map[string]string `json:"labels"`
	ExpertID             string            `json:"expert_id,omitempty"`
	ExpertVersionID      string            `json:"expert_version_id,omitempty"`
	ExpertGroupID        string            `json:"expert_group_id,omitempty"`
	ExpertGroupVersionID string            `json:"expert_group_version_id,omitempty"`
	SkillID              string            `json:"skill_id,omitempty"`
	SkillVersionID       string            `json:"skill_version_id,omitempty"`
	Timeout              time.Duration     `json:"-"`
	TimeoutSeconds       int               `json:"timeout_seconds"`
	Retries              int               `json:"retries"`
	MaxToolCalls         int               `json:"max_tool_calls"`
	MaxTokens            int64             `json:"max_tokens"`
	CreatedBy            string            `json:"created_by,omitempty"`
	UpdatedBy            string            `json:"updated_by,omitempty"`
}

// RunApplication records only the identity and allowed locators needed for this run.
type RunApplication struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	ProjectScopeID string       `json:"project_scope_id"`
	ProjectName    string       `json:"project_name"`
	RuntimeKind    string       `json:"runtime_kind"`
	Bindings       []RunBinding `json:"bindings,omitempty"`
}

type RunBinding struct {
	ResourceID string         `json:"resource_id"`
	Locator    map[string]any `json:"locator,omitempty"`
}

type Run struct {
	Applications          []RunApplication  `json:"-"`
	CompletedBatches      []ExecutionResult `json:"-"`
	Attempt               int               `json:"-"`
	ID                    string            `json:"id"`
	TaskID                string            `json:"task_id"`
	TaskName              string            `json:"task_name,omitempty"`
	ScopeID               string            `json:"scope_id"`
	Trigger               string            `json:"trigger"`
	Status                string            `json:"status"`
	WindowStart           time.Time         `json:"window_start"`
	WindowEnd             time.Time         `json:"window_end"`
	ReportMarkdown        string            `json:"report_markdown,omitempty"`
	ResultLevel           string            `json:"result_level"`
	NotificationRequested bool              `json:"notification_requested"`
	NotificationReason    string            `json:"notification_reason,omitempty"`
	NotificationLevel     string            `json:"notification_level,omitempty"`
	NotificationContent   string            `json:"notification_content,omitempty"`
	ToolCallCount         int               `json:"tool_call_count,omitempty"`
	TotalTokens           int64             `json:"total_tokens,omitempty"`
	Partial               bool              `json:"partial,omitempty"`
	ErrorCode             string            `json:"error_code,omitempty"`
	ErrorMessage          string            `json:"error_message,omitempty"`
	StartedAt             *time.Time        `json:"started_at,omitempty"`
	CompletedAt           *time.Time        `json:"completed_at,omitempty"`
	TargetStates          []TargetState     `json:"target_states,omitempty"`
	ExecutionIDs          []string          `json:"execution_ids,omitempty"`
	EvidenceIDs           []string          `json:"evidence_ids,omitempty"`
}

type TargetState struct {
	ResourceID  string   `json:"resource_id"`
	Status      string   `json:"status"`
	ToolCalls   int      `json:"tool_calls"`
	ErrorCode   string   `json:"error_code,omitempty"`
	ExecutionID string   `json:"execution_id,omitempty"`
	EvidenceIDs []string `json:"evidence_ids,omitempty"`
}

type Job struct {
	ID, RunID, LeaseOwner string
	Attempt, MaxAttempts  int
}

type ExecutionResult struct {
	ReportMarkdown        string
	ResultLevel           string
	NotificationRequested bool
	NotificationReason    string
	NotificationLevel     string
	NotificationContent   string
	ToolCallCount         int
	TotalTokens           int64
	Partial               bool
	Events                []EventInput
	TargetStates          []TargetState
	ExecutionIDs          []string
	EvidenceIDs           []string
	VerifiedEvidenceIDs   []string
	Recovered             bool
	Facts                 []string
	Sources               []string
	Unchecked             []string
}

type EventInput struct {
	Level string `json:"level"`
	Title string `json:"statement"`
}

type Event struct {
	ID        string    `json:"id"`
	RunID     string    `json:"run_id"`
	TaskID    string    `json:"task_id"`
	TaskName  string    `json:"task_name"`
	ScopeID   string    `json:"scope_id"`
	Level     string    `json:"level"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
}

type RunCursor struct {
	WindowStart time.Time `json:"window_start"`
	ID          string    `json:"id"`
}

type Summary struct {
	TaskCount          int `json:"task_count"`
	ActiveTaskCount    int `json:"active_task_count"`
	TodayQueuedRuns    int `json:"today_queued_runs"`
	TodayRunCount      int `json:"today_run_count"`
	TodaySucceededRuns int `json:"today_succeeded_runs"`
	TodayFailedRuns    int `json:"today_failed_runs"`
	TodayEventCount    int `json:"today_event_count"`
}

type NotificationChannelPatch struct {
	ScopeID            string            `json:"scope_id"`
	Name               *string           `json:"name"`
	Status             *string           `json:"status"`
	RateLimitPerMinute *int              `json:"rate_limit_per_minute"`
	Config             map[string]string `json:"config"`
}
type NotificationChannel struct {
	ID                 string            `json:"id"`
	ScopeID            string            `json:"scope_id"`
	Name               string            `json:"name"`
	Kind               string            `json:"kind"`
	Config             map[string]string `json:"config"`
	ConfigVersion      int               `json:"config_version"`
	Status             string            `json:"status"`
	RateLimitPerMinute int               `json:"rate_limit_per_minute"`
	Inherited          bool              `json:"inherited,omitempty"`

	CreatedBy string `json:"created_by,omitempty"`
	UpdatedBy string `json:"updated_by,omitempty"`
}

type NotificationProvider = notification.ProviderDescriptor

// NotificationRule routes requested inspection notifications. Every matching
// rule contributes its own notifications to the run.
type NotificationRulePatch struct {
	ScopeID          string                 `json:"scope_id"`
	Name             *string                `json:"name"`
	Status           *string                `json:"status"`
	Conditions       *[]RuleCondition       `json:"conditions"`
	ConditionMatch   *string                `json:"condition_match"`
	ActiveDays       *[]string              `json:"active_days"`
	ActiveDates      *[]string              `json:"active_dates"`
	ActiveStart      *string                `json:"active_start"`
	ActiveEnd        *string                `json:"active_end"`
	Priority         *int                   `json:"priority"`
	SubjectTemplate  *string                `json:"subject_template"`
	BodyTemplate     *string                `json:"body_template"`
	ChannelIDs       *[]string              `json:"channel_ids"`
	ChannelTemplates *[]RuleChannelTemplate `json:"channel_templates"`
}

func (p NotificationRulePatch) apply(v NotificationRule) NotificationRule {
	if p.Name != nil {
		v.Name = *p.Name
	}
	if p.Status != nil {
		v.Status = *p.Status
	}
	if p.Conditions != nil {
		v.Conditions = *p.Conditions
	}
	if p.ConditionMatch != nil {
		v.ConditionMatch = *p.ConditionMatch
	}
	if p.ActiveDays != nil {
		v.ActiveDays = *p.ActiveDays
	}
	if p.ActiveDates != nil {
		v.ActiveDates = *p.ActiveDates
	}
	if p.ActiveStart != nil {
		v.ActiveStart = *p.ActiveStart
	}
	if p.ActiveEnd != nil {
		v.ActiveEnd = *p.ActiveEnd
	}
	if p.Priority != nil {
		v.Priority = *p.Priority
	}
	if p.SubjectTemplate != nil {
		v.SubjectTemplate = *p.SubjectTemplate
	}
	if p.BodyTemplate != nil {
		v.BodyTemplate = *p.BodyTemplate
	}
	if p.ChannelIDs != nil {
		v.ChannelIDs = *p.ChannelIDs
	}
	if p.ChannelTemplates != nil {
		v.ChannelTemplates = *p.ChannelTemplates
	}
	if p.ChannelIDs != nil && p.ChannelTemplates == nil {
		v.ChannelTemplates = slices.DeleteFunc(slices.Clone(v.ChannelTemplates), func(c RuleChannelTemplate) bool { return !slices.Contains(v.ChannelIDs, c.ChannelID) })
	}
	return v
}

type NotificationRule struct {
	ID               string                `json:"id"`
	ScopeID          string                `json:"scope_id"`
	Name             string                `json:"name"`
	Status           string                `json:"status"`
	Conditions       []RuleCondition       `json:"conditions"`
	ConditionMatch   string                `json:"condition_match"`
	ActiveDays       []string              `json:"active_days"`
	ActiveDates      []string              `json:"active_dates"`
	ActiveStart      string                `json:"active_start,omitempty"`
	ActiveEnd        string                `json:"active_end,omitempty"`
	Priority         int                   `json:"priority"`
	SubjectTemplate  string                `json:"subject_template"`
	BodyTemplate     string                `json:"body_template"`
	ChannelIDs       []string              `json:"channel_ids"`
	ChannelTemplates []RuleChannelTemplate `json:"channel_templates"`
	Inherited        bool                  `json:"inherited,omitempty"`
	CreatedBy        string                `json:"created_by,omitempty"`
	UpdatedBy        string                `json:"updated_by,omitempty"`
}

// RuleCondition applies an operator to task scope type, task label, or result
// level. Values match either any or all entries according to ValueMatch.
type RuleCondition struct {
	JoinWithPrevious string   `json:"join_with_previous,omitempty"`
	Field            string   `json:"field"`
	LabelKey         string   `json:"label_key,omitempty"`
	Operator         string   `json:"operator"`
	Values           []string `json:"values"`
	ValueMatch       string   `json:"value_match"`
}

type RuleChannelTemplate struct {
	ChannelID       string `json:"channel_id"`
	SubjectTemplate string `json:"subject_template"`
	BodyTemplate    string `json:"body_template"`
	BodyFormat      string `json:"body_format"`
}

type NotificationRecord struct {
	ID           string     `json:"id"`
	RunID        string     `json:"run_id"`
	ChannelID    string     `json:"channel_id"`
	ChannelName  string     `json:"channel_name"`
	Status       string     `json:"status"`
	Subject      string     `json:"subject"`
	Message      string     `json:"message"`
	ErrorMessage string     `json:"error_message,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
}

// NotificationJob carries the message rendered when the inspection completed.
type NotificationJob struct {
	ID          string
	ScopeID     string
	ChannelID   string
	Subject     string
	Message     string
	BodyFormat  string
	Attempt     int
	MaxAttempts int
}
