// Package inspection owns scheduled, read-only AI inspection tasks.
package inspection

import (
	"slices"
	"time"

	"opsseek/backend/notification"
)

type Page[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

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

// Task defines a scheduled AI inspection. Description is optional, but when
// present it is the highest-priority business instruction for the execution.
type Task struct {
	ID                   string            `json:"id"`
	ScopeID              string            `json:"scope_id"`
	Name                 string            `json:"name"`
	Description          string            `json:"description,omitempty"`
	Cron                 string            `json:"cron"`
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
	Timeout              time.Duration     `json:"timeout"`
	TimeoutSeconds       int               `json:"timeout_seconds"`
	Retries              int               `json:"retries"`
	MaxToolCalls         int               `json:"max_tool_calls"`
	MaxTokens            int64             `json:"max_tokens"`
	CreatedBy            string            `json:"created_by,omitempty"`
	UpdatedBy            string            `json:"updated_by,omitempty"`
}

type Run struct {
	Attempt               int           `json:"-"`
	ID                    string        `json:"id"`
	TaskID                string        `json:"task_id"`
	TaskName              string        `json:"task_name,omitempty"`
	ScopeID               string        `json:"scope_id"`
	Trigger               string        `json:"trigger"`
	Status                string        `json:"status"`
	WindowStart           time.Time     `json:"window_start"`
	WindowEnd             time.Time     `json:"window_end"`
	ReportMarkdown        string        `json:"report_markdown,omitempty"`
	ResultLevel           string        `json:"result_level"`
	NotificationRequested bool          `json:"notification_requested"`
	NotificationReason    string        `json:"notification_reason,omitempty"`
	ToolCallCount         int           `json:"tool_call_count,omitempty"`
	TotalTokens           int64         `json:"total_tokens,omitempty"`
	Partial               bool          `json:"partial,omitempty"`
	ErrorCode             string        `json:"error_code,omitempty"`
	ErrorMessage          string        `json:"error_message,omitempty"`
	StartedAt             *time.Time    `json:"started_at,omitempty"`
	CompletedAt           *time.Time    `json:"completed_at,omitempty"`
	TargetStates          []TargetState `json:"target_states,omitempty"`
	ExecutionIDs          []string      `json:"execution_ids,omitempty"`
	EvidenceIDs           []string      `json:"evidence_ids,omitempty"`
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
	ToolCallCount         int
	TotalTokens           int64
	Partial               bool
	Events                []EventInput
	TargetStates          []TargetState
	ExecutionIDs          []string
	EvidenceIDs           []string
}

type EventInput struct {
	Level string
	Title string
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

type Cursor struct {
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"id"`
}

type RunCursor struct {
	WindowStart time.Time `json:"window_start"`
	ID          string    `json:"id"`
}

type EventPage struct {
	Items      []Event `json:"items"`
	Limit      int     `json:"limit"`
	HasMore    bool    `json:"has_more"`
	NextCursor *Cursor `json:"next_cursor,omitempty"`
	Total      *int64  `json:"total"`
}

type RunPage struct {
	Items      []Run      `json:"items"`
	Limit      int        `json:"limit"`
	HasMore    bool       `json:"has_more"`
	NextCursor *RunCursor `json:"next_cursor,omitempty"`
	Total      *int64     `json:"total"`
}

type NotificationRecordPage struct {
	Items      []NotificationRecord `json:"items"`
	Limit      int                  `json:"limit"`
	HasMore    bool                 `json:"has_more"`
	NextCursor *Cursor              `json:"next_cursor,omitempty"`
	Total      *int64               `json:"total"`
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

type NotificationChannel struct {
	ID                   string            `json:"id"`
	ScopeID              string            `json:"scope_id"`
	Name                 string            `json:"name"`
	Kind                 string            `json:"kind"`
	Config               map[string]string `json:"config"`
	ConfigVersion        int               `json:"config_version"`
	Status               string            `json:"status"`
	RateLimitPerMinute   int               `json:"rate_limit_per_minute"`
	ShareWithChildren    bool              `json:"share_with_children"`
	Inherited            bool              `json:"inherited,omitempty"`
	ShareWithChildrenSet bool              `json:"-"`
	WebhookURL           string            `json:"-"`
	CreatedBy            string            `json:"created_by,omitempty"`
	UpdatedBy            string            `json:"updated_by,omitempty"`
}

type NotificationProvider = notification.ProviderDescriptor

// NotificationRule routes requested inspection notifications. The most specific
// matching rule wins, preventing one run from being sent by several scopes.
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

// NotificationJob is a durable delivery request generated by one inspection
// run. It contains no report content or credentials; both stay in their
// authoritative stores until the worker sends the notification.
type NotificationJob struct {
	ID          string
	RunID       string
	ScopeID     string
	ChannelID   string
	Subject     string
	Message     string
	BodyFormat  string
	Attempt     int
	MaxAttempts int
}
