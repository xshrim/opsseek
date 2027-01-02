// Package inspection owns scheduled, read-only AI inspection tasks.
package inspection

import (
	"slices"
	"time"

	"opsseek/backend/engine"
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

	ResultInfo     = "info"
	ResultNotice   = "notice"
	ResultWarning  = "warning"
	ResultCritical = "critical"
)

// MaxResultLevel preserves the highest inspection result level across failed attempts.
func MaxResultLevel(left, right string) string {
	levels := []string{ResultInfo, ResultNotice, ResultWarning, ResultCritical}
	if slices.Index(levels, right) > slices.Index(levels, left) {
		return right
	}
	return left
}

type EventFilter struct {
	Query, Content, Task, TaskID, EventID string
	From, To                              *time.Time
	Levels                                []string
}

type RunFilter struct {
	Summary bool
	TaskID  string
	IDs     []string
}

// Task defines a scheduled AI inspection. Description is optional, but when
// present it is the highest-priority business instruction for the execution.
type TaskFilter struct{ TaskID, Query, Name, Schedule, Status, Target string }
type TaskPatch struct {
	RefreshVersions      bool               `json:"refresh_versions"`
	Revision             *int64             `json:"revision"`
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
	ExpertGroupID        *string            `json:"expert_group_id"`
	SkillID              *string            `json:"skill_id"`
	Labels               *map[string]string `json:"labels"`
	TimeoutSeconds       *int               `json:"timeout_seconds"`
	Retries              *int               `json:"retries"`

	Collaboration *int   `json:"collaboration"`
	MaxToolCalls  *int   `json:"max_tool_calls"`
	MaxTokens     *int64 `json:"max_tokens"`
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
	if p.ExpertGroupID != nil {
		v.ExpertGroupID = *p.ExpertGroupID
	}
	if p.SkillID != nil {
		v.SkillID = *p.SkillID
	}
	if p.Labels != nil {
		v.Labels = *p.Labels
	}
	if p.Retries != nil {
		v.Retries = *p.Retries
	}
	if p.Collaboration != nil {
		v.Collaboration = *p.Collaboration
	}
	if p.MaxToolCalls != nil {
		v.MaxToolCalls = *p.MaxToolCalls
	}
	if p.MaxTokens != nil {
		v.MaxTokens = *p.MaxTokens
	}
	if p.TimeoutSeconds != nil {
		v.TimeoutSeconds = *p.TimeoutSeconds
	}
	return v
}

type TaskRunSummary struct {
	ID          string    `json:"id"`
	WindowStart time.Time `json:"window_start"`
	Status      string    `json:"status"`
}

type Task struct {
	LastRun              *TaskRunSummary `json:"last_run,omitempty"`
	debugTaskID          string
	Revision             int64             `json:"revision"`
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
	Labels               map[string]string `json:"labels"`
	ExpertID             string            `json:"expert_id,omitempty"`
	ExpertVersionID      string            `json:"expert_version_id,omitempty"`
	ExpertGroupID        string            `json:"expert_group_id,omitempty"`
	ExpertGroupVersionID string            `json:"expert_group_version_id,omitempty"`
	SkillID              string            `json:"skill_id,omitempty"`
	SkillVersionID       string            `json:"skill_version_id,omitempty"`
	TimeoutSeconds       int               `json:"timeout_seconds"`
	Retries              int               `json:"retries"`

	Collaboration int    `json:"collaboration"`
	MaxToolCalls  int    `json:"max_tool_calls"`
	MaxTokens     int64  `json:"max_tokens"`
	CreatedBy     string `json:"created_by,omitempty"`
	UpdatedBy     string `json:"updated_by,omitempty"`
}

func (t Task) Timeout() time.Duration { return time.Duration(t.TimeoutSeconds) * time.Second }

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

type AttemptSummary struct {
	Estimated     bool          `json:"estimated,omitempty"`
	TargetStates  []TargetState `json:"target_states,omitempty"`
	ExecutionIDs  []string      `json:"execution_ids,omitempty"`
	EvidenceIDs   []string      `json:"evidence_ids,omitempty"`
	ToolCallCount int           `json:"tool_call_count"`
	TotalTokens   int64         `json:"total_tokens"`
	ResultLevel   string        `json:"result_level,omitempty"`
	Unchecked     []string      `json:"unchecked,omitempty"`
	Attempt       int           `json:"attempt"`
	ErrorCode     string        `json:"error_code"`
	CompletedAt   time.Time     `json:"completed_at"`
}
type Run struct {
	Collaboration  int                        `json:"collaboration,omitempty"`
	Estimated      bool                       `json:"estimated,omitempty"`
	Summary        bool                       `json:"summary,omitempty"`
	ReportEvidence []engine.EvidenceReference `json:"-"`
	ExecutorName   string                     `json:"executor_name,omitempty"`
	TriggeredBy    string                     `json:"triggered_by,omitempty"`
	Applications   []RunApplication           `json:"-"`
	Attempt        int                        `json:"-"`
	ID             string                     `json:"id"`
	TaskID         string                     `json:"task_id"`
	TaskName       string                     `json:"task_name,omitempty"`
	ScopeID        string                     `json:"scope_id"`
	Trigger        string                     `json:"trigger"`
	Status         string                     `json:"status"`
	WindowStart    time.Time                  `json:"window_start"`

	ReportAttempt int              `json:"report_attempt,omitempty"`
	Attempts      []AttemptSummary `json:"attempts,omitempty"`
	Unchecked     []string         `json:"unchecked"`
	Evidence      string           `json:"evidence"`
	Knowledge     string           `json:"knowledge"`
	Reason        string           `json:"reason"`
	Content       string           `json:"content,omitempty"`
	ResultLevel   string           `json:"result_level"`

	ToolCallCount int           `json:"tool_call_count,omitempty"`
	TotalTokens   int64         `json:"total_tokens,omitempty"`
	Partial       bool          `json:"partial,omitempty"`
	ErrorCode     string        `json:"error_code,omitempty"`
	ErrorMessage  string        `json:"error_message,omitempty"`
	StartedAt     *time.Time    `json:"started_at,omitempty"`
	CompletedAt   *time.Time    `json:"completed_at,omitempty"`
	TargetStates  []TargetState `json:"target_states,omitempty"`
	ExecutionIDs  []string      `json:"execution_ids,omitempty"`
	EvidenceIDs   []string      `json:"evidence_ids,omitempty"`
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
	Estimated                   bool `json:"estimated,omitempty"`
	BudgetExhausted             bool
	Evidence, Knowledge, Reason string
	ReportAttempt               int
	AllowPreviousReport         bool
	Content                     string
	ResultLevel                 string

	ToolCallCount int
	TotalTokens   int64
	Partial       bool
	TargetStates  []TargetState
	ExecutionIDs  []string
	EvidenceIDs   []string
	Unchecked     []string
}

// Event is the final result of a successful non-debug run. ID is the run ID.
type Event struct {
	ProjectID          string            `json:"pid"`
	Project            string            `json:"project"`
	TeamID             string            `json:"gid"`
	Team               string            `json:"team"`
	NotificationStatus string            `json:"notification_status,omitempty"`
	ID                 string            `json:"id"`
	TaskID             string            `json:"tid"`
	TaskName           string            `json:"task"`
	TaskLabels         map[string]string `json:"labels"`
	ScopeID            string            `json:"sid"`
	Scope              string            `json:"scope"`
	ScopeName          string            `json:"sname"`
	Trigger            string            `json:"trigger"`
	ActorID            string            `json:"uid"`
	Actor              string            `json:"actor"`
	CreatedAt          time.Time         `json:"ctime"`
	Duration           int64             `json:"duration"` // milliseconds
	Status             string            `json:"status"`
	Level              string            `json:"level"`
	Unchecked          []string          `json:"unchecked"`
	Content            string            `json:"content"`
	Evidence           string            `json:"evidence"`
	Knowledge          string            `json:"knowledge"`
	Reason             string            `json:"reason"`
}

type RunCursor struct {
	WindowStart time.Time `json:"window_start"`
	ID          string    `json:"id"`
}

type Summary struct {
	LatestEventID      string                     `json:"latest_event_id"`
	LastRuns           map[string]*TaskRunSummary `json:"last_runs,omitempty"`
	TodayStart         time.Time                  `json:"today_start"`
	TomorrowStart      time.Time                  `json:"tomorrow_start"`
	TaskCount          int                        `json:"task_count"`
	ActiveTaskCount    int                        `json:"active_task_count"`
	TodayQueuedRuns    int                        `json:"today_queued_runs"`
	TodayRunCount      int                        `json:"today_run_count"`
	TodaySucceededRuns int                        `json:"today_succeeded_runs"`
	TodayFailedRuns    int                        `json:"today_failed_runs"`
	TodayEventCount    int                        `json:"today_event_count"`
	EventCount24h      int                        `json:"event_count_24h"`
}

const DefaultChannelRateLimit = 1000

type NotificationChannelPatch struct {
	Revision           int64              `json:"revision"`
	RateLimitPerMinute *int               `json:"rate_limit_per_minute"`
	ClearTLS           bool               `json:"clear_tls"`
	ScopeID            string             `json:"scope_id"`
	Name               *string            `json:"name"`
	Status             *string            `json:"status"`
	Labels             *map[string]string `json:"labels"`
	Config             map[string]string  `json:"config"`
}
type NotificationChannelDraft struct {
	ChannelID string            `json:"channel_id"`
	Revision  int64             `json:"revision"`
	ScopeID   string            `json:"scope_id"`
	Kind      string            `json:"kind"`
	Config    map[string]string `json:"config"`
	ClearTLS  bool              `json:"clear_tls"`
}

type ChannelConnectionTest struct {
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	LatencyMS int64     `json:"latency_ms"`
	CheckedAt time.Time `json:"checked_at"`
}

type NotificationChannel struct {
	LastConnectionTest *ChannelConnectionTest `json:"last_connection_test,omitempty"`
	Revision           int64                  `json:"revision"`
	RateLimitPerMinute int                    `json:"rate_limit_per_minute"`
	ID                 string                 `json:"id"`
	ScopeID            string                 `json:"scope_id"`
	Name               string                 `json:"name"`
	Kind               string                 `json:"kind"`
	Config             map[string]string      `json:"config"`
	ConfigVersion      int                    `json:"config_version"`
	Status             string                 `json:"status"`
	Labels             map[string]string      `json:"labels"`
	Inherited          bool                   `json:"inherited,omitempty"`

	CreatedBy string `json:"created_by,omitempty"`
	UpdatedBy string `json:"updated_by,omitempty"`
}

type NotificationProvider = notification.ProviderDescriptor

type NotificationSchedule struct {
	Days       []string                `json:"days,omitempty"`
	Dates      []string                `json:"dates,omitempty"`
	DayNumbers []int                   `json:"day_numbers,omitempty"`
	Ranges     []NotificationTimeRange `json:"ranges,omitempty"`
}

type NotificationRulePatch struct {
	Revision          *int64                   `json:"revision"`
	ValidFrom         *string                  `json:"valid_from"`
	ValidUntil        *string                  `json:"valid_until"`
	Labels            *map[string]string       `json:"labels"`
	ActiveDayNumbers  *[]int                   `json:"active_day_numbers"`
	ExceptionSchedule *NotificationSchedule    `json:"exception_schedule"`
	ScopeID           string                   `json:"scope_id"`
	Name              *string                  `json:"name"`
	Status            *string                  `json:"status"`
	Conditions        *[]RuleCondition         `json:"conditions"`
	ActiveDays        *[]string                `json:"active_days"`
	ActiveDates       *[]string                `json:"active_dates"`
	ActiveRanges      *[]NotificationTimeRange `json:"active_ranges"`
	Targets           *[]NotificationTarget    `json:"targets"`
}

func (p NotificationRulePatch) apply(v NotificationRule) NotificationRule {
	if p.ValidFrom != nil {
		v.ValidFrom = *p.ValidFrom
	}
	if p.ValidUntil != nil {
		v.ValidUntil = *p.ValidUntil
	}
	if p.Labels != nil {
		v.Labels = *p.Labels
	}
	if p.Name != nil {
		v.Name = *p.Name
	}
	if p.Status != nil {
		v.Status = *p.Status
	}
	if p.Conditions != nil {
		v.Conditions = *p.Conditions
	}
	if p.ActiveDayNumbers != nil {
		v.ActiveDayNumbers = *p.ActiveDayNumbers
	}
	if p.ExceptionSchedule != nil {
		v.ExceptionSchedule = *p.ExceptionSchedule
	}
	if p.ActiveDays != nil {
		v.ActiveDays = *p.ActiveDays
	}
	if p.ActiveDates != nil {
		v.ActiveDates = *p.ActiveDates
	}
	if p.ActiveRanges != nil {
		v.ActiveRanges = *p.ActiveRanges
	}
	if p.Targets != nil {
		v.Targets = *p.Targets
	}
	return v
}

type NotificationRule struct {
	Revision          int64                   `json:"revision"`
	ValidFrom         string                  `json:"valid_from,omitempty"`
	ValidUntil        string                  `json:"valid_until,omitempty"`
	Labels            map[string]string       `json:"labels"`
	ActiveDayNumbers  []int                   `json:"active_day_numbers,omitempty"`
	ExceptionSchedule NotificationSchedule    `json:"exception_schedule"`
	TargetCount       int                     `json:"target_count"`
	ID                string                  `json:"id"`
	ScopeID           string                  `json:"scope_id"`
	Name              string                  `json:"name"`
	Status            string                  `json:"status"`
	Conditions        []RuleCondition         `json:"conditions"`
	ActiveDays        []string                `json:"active_days"`
	ActiveDates       []string                `json:"active_dates"`
	ActiveRanges      []NotificationTimeRange `json:"active_ranges"`
	Targets           []NotificationTarget    `json:"targets"`
	Inherited         bool                    `json:"inherited,omitempty"`
	CreatedBy         string                  `json:"created_by,omitempty"`
	UpdatedBy         string                  `json:"updated_by,omitempty"`
}

type NotificationTimeRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// RuleCondition matches one field of an eligible scheduled event.
type RuleCondition struct {
	JoinWithPrevious string   `json:"join_with_previous,omitempty"`
	Field            string   `json:"field"`
	LabelKey         string   `json:"label_key,omitempty"`
	Operator         string   `json:"operator"`
	Values           []string `json:"values"`
	ValueMatch       string   `json:"value_match"`
}

type NotificationTarget struct {
	Enabled         bool              `json:"enabled"`
	Recipients      []string          `json:"recipients"`
	Tags            map[string]string `json:"tags"`
	ChannelKind     string            `json:"-"`
	ChannelID       string            `json:"channel_id"`
	SubjectTemplate string            `json:"subject_template"`
	BodyTemplate    string            `json:"body_template"`
	BodyFormat      string            `json:"body_format"`
}

type NotificationRecord struct {
	ScopeID      string     `json:"scope_id"`
	RetryAttempt int        `json:"retry_attempt,omitempty"`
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
	Generation    int
	Interruptions int
	ConfigVersion int
	Recipients    []string
	ID            string
	ScopeID       string
	ChannelID     string
	Subject       string
	Message       string
	Tags          map[string]string
	BodyFormat    string
	Attempt       int
	MaxAttempts   int
}
