import { appURL } from './health';

export interface User {
  id: string;
  email: string;
  phone: string;
  name: string;
  status: string;
  must_change_password: boolean;
  created_at: string;
  updated_at: string;
  created_by?: string;
  updated_by?: string;
  can_manage?: boolean;
}

export interface UserPreferences {
  theme: 'auto' | 'light' | 'dark';
  sidebar_mode: 'fixed' | 'hover';
  sidebar_collapsed: boolean;
  page_size: 10 | 20 | 50 | 100;
  auto_load_more: boolean;
  avatar_updated_at?: string;
}

export interface SessionContext {
  platform_admin: boolean;
  platform_role: boolean;
}

export interface AuditEvent {
  actor_user_id: string;
  action: string;
  target_type: string;
  target_id: string;
  scope_id: string;
  result: string;
  request_id: string;
  client_ip: string;
  details: Record<string, unknown>;
  created_at: string;
}

export interface Scope {
  id: string;
  type: string;
  parent_id?: string;
  status: string;
}

export interface Platform {
  id: string;
  scope: Scope;
  name: string;
  status: string;
  created_at: string;
  updated_at: string;
}

export interface Team {
  id: string;
  platform_id: string;
  scope: Scope;
  name: string;
  description: string;
  icon: string;
  labels: Record<string, string>;
  owner_ids: string[];
  status: string;
  created_at: string;
  updated_at: string;
  created_by?: string;
  updated_by?: string;
}

export interface Project {
  id: string;
  platform_id: string;
  team_id: string;
  scope: Scope;
  name: string;
  description: string;
  icon: string;
  labels: Record<string, string>;
  importance_level: 'ITP1' | 'ITP2' | 'ITP3' | 'ITP4';
  technical_owner_ids: string[];
  operations_owner_ids: string[];
  summary: {
    applications: number;
    applications_healthy: number;
    instances: number;
    instances_healthy: number;
    resources: number;
    events: number;
    dependencies: number;
  };
  status: string;
  created_at: string;
  updated_at: string;
  created_by?: string;
  updated_by?: string;
}

export interface DeleteSummary {
  teams: number;
  projects: number;
  applications: number;
  instances: number;
  role_bindings: number;
  resources: number;
}

export interface ApplicationInstance {
  id: string;
  application_id: string;
  name: string;
  endpoints: string[];
  endpoints_pending: boolean;
  endpoints_checked_at?: string;
  runtime_kind: string;
  target_resource_id: string;
  target_resource_name?: string;
  target_resource_kind?: string;
  selector: Record<string, unknown>;
  log_binding: Record<string, unknown>;
  status: string;
}
export type DependencyDirection = 'forward' | 'reverse' | 'both';
export interface ApplicationDependency {
  direction?: DependencyDirection;
  id: string;
  application_id: string;
  target_resource_id: string;
  target_resource_name?: string;
  target_resource_kind?: string;
  dependency_kind: string;
  binding: Record<string, unknown>;
  status: string;
}
export interface ApplicationRelation {
  direction?: DependencyDirection;
  id: string;
  application_id: string;
  target_application_id: string;
  target_application_name?: string;
  relation_kind: 'depends_on';
  status: string;
}
export interface Application {
  id: string;
  project_id: string;
  name: string;
  description: string;
  runtime_kind: string;
  status: string;
  external_uid?: string;
  labels: Record<string, string>;
  critical: boolean;
  technical_owner_ids: string[];
  operations_owner_ids: string[];
  instances: ApplicationInstance[];
  dependencies: ApplicationDependency[];
  relations: ApplicationRelation[];
  created_at: string;
  updated_at: string;
  created_by?: string;
  updated_by?: string;
}
export interface ProjectWorkspace {
  summary: {
    project_id: string;
    applications: number;
    instances: number;
    resources: number;
    dependencies: number;
    events: number;
  };
  resources: Array<{
    id: string;
    name: string;
    kind: string;
    scope_type: 'platform' | 'team' | 'project' | string;
    application_reference_count: number;
  }>;
  events: Array<{
    id: string;
    target_resource_ids: string[];
    level: string;
    title: string;
    status: string;
  }>;
  applications: Application[];
}
export interface WorkspaceEndpoint {
  application_id: string;
  instance_id: string;
  name: string;
  endpoints: string[];
  endpoints_pending: boolean;
}
export interface ProjectTopology {
  nodes: Array<{
    id: string;
    kind: string;
    name: string;
    scope_id?: string;
    project_id?: string;
    project_name?: string;
    resource_kind?: string;
    instances?: Array<
      Pick<
        ApplicationInstance,
        'id' | 'name' | 'endpoints' | 'endpoints_pending'
      >
    >;
    metadata?: Record<string, unknown>;
    position?: { x: number; y: number };
  }>;
  edges: Array<{
    id: string;
    source_id: string;
    target_id: string;
    relation: string;
    metadata?: Record<string, unknown>;
  }>;
}

export interface ListResult<T> {
  items: T[];
  total: number | null;
  has_more: boolean;
  next: string | null;
}

async function fetchAllPages<T>(
  readPage: (page: number, pageSize: number) => Promise<ListResult<T>>,
  pageSize = 100
): Promise<T[]> {
  const first = await readPage(1, pageSize);
  const pages = Math.ceil((first.total ?? first.items.length) / pageSize);
  if (pages <= 1) return first.items;
  const remaining: T[] = [];
  for (let page = 2; page <= pages; page += 1) {
    remaining.push(...(await readPage(page, pageSize)).items);
  }
  return [...first.items, ...remaining];
}

export interface Resource {
  connection_test?: boolean;
  permissions?: string[];
  connection_check?: ConnectionCheck;
  id: string;
  scope_id: string;
  kind: string;
  form?: string;
  agent_ref?: string;
  schema_version: number;
  name: string;
  status: 'active' | 'disabled';
  external_uid?: string;
  source_resource_id?: string;
  labels: Record<string, string>;
  config: Record<string, unknown>;
  credential_configured?: boolean;
  application_count?: number;
  created_at: string;
  updated_at: string;
  created_by?: string;
  updated_by?: string;
  updated_by_name?: string;
}

export interface ApplicationReference {
  application_id: string;
  application_name: string;
  project_id: string;
  project_name: string;
  relation_type: string;
}

export interface ResourceSchema {
  tools?: { name: string; description: string }[];
  id: string;
  kind: string;
  version: number;
  schema: {
    required?: string[];
    properties?: Record<
      string,
      {
        title?: string;
        type?: string;
        format?: string;
        description?: string;
        enum?: string[];
        sensitive?: boolean;
        items?: unknown;
      }
    >;
  };
  status: string;
  name: string;
  description: string;
  icon: string;
}

export interface KnowledgeIndexState {
  knowledge_base_id: string;
  status: 'pending' | 'indexing' | 'ready' | 'failed';
  document_count: number;
  chunk_count: number;
  error?: string;
  updated_at?: string;
}

export type ConnectorCapability =
  | 'kubernetes_read'
  | 'host_info'
  | 'host_metrics'
  | 'host_processes'
  | 'host_file_logs'
  | 'host_health'
  | 'query_metrics'
  | 'query_logs'
  | 'query_traces'
  | 'get_events';

export interface ConnectionCheck {
  id: string;
  resource_id: string;
  endpoint?: string;
  status: 'succeeded' | 'failed';
  error_category?: string;
  message: string;
  latency_ms: number;
  capabilities: ConnectorCapability[];
  checked_by?: string;
  checked_at: string;
}

export interface Relation {
  id: string;
  source_resource_id: string;
  target_resource_id: string;
  relation_type: string;
  attributes: Record<string, unknown>;
  discovery_source: string;
  confidence: number;
  confirmed: boolean;
  created_at: string;
}

export interface TopologyNode {
  resource: Resource;
  depth: number;
}

export interface AIConnectionResult {
  provider_id?: string;
  model_name: string;
  status: string;
  latency_ms: number;
  message: string;
}

export interface ProviderAvailability {
  provider_type: string;
  provider_id: string;
  name: string;
  models: Array<{
    name: string;
    context_window_tokens?: number;
    capabilities: string[];
  }>;
  default: boolean;
}

export interface ProviderModel {
  name: string;
  context_window_tokens: number;
  max_output_tokens?: number;
  temperature?: number;
  temperature_mutable?: boolean;
  tags: string[];
  status: 'active' | 'disabled';
  priority?: number;
}

export interface ProviderConfig {
  provider_type: string;
  protocol?: string;
  base_url: string;
  timeout_seconds?: number;
  max_concurrency?: number;
  rate_limit_per_minute?: number;
  default_model?: string;
  models: ProviderModel[];
}

export interface Provider {
  id: string;
  scope_id: string;
  name: string;
  status: string;
  tags?: string[];
  config: ProviderConfig;
  last_connection_test?: {
    status: string;
    message?: string;
    latency_ms: number;
    checked_at: string;
  };
  created_by?: string;
  updated_by?: string;
  created_at?: string;
  updated_at?: string;
}

export interface ScopeProviderBinding {
  scope_id: string;
  provider_id: string;
  tag: string;
  created_at: string;
  updated_at: string;
  created_by?: string;
  updated_by?: string;
}

export interface EngineCatalogItem {
  id: string;
  scope_id: string;
  name: string;
  description: string;
  icon: string;
  config: Record<string, unknown>;
  status: string;
  tags?: string[];
  created_by?: string;
  updated_by?: string;
}

export interface EngineBinding {
  scope_id: string;
  engine_id: string;
  tag: string;
  created_by?: string;
  updated_by?: string;
}

export interface SkillCatalogItem {
  reference_count?: number;
  id: string;
  scope_id: string;
  name: string;
  description: string;
  objects?: string;
  version?: string;
  source: 'built-in' | 'imported' | 'user';
  default_version_id: string;
  tags: string[];
  maintainer: string;
  status: string;
  created_by?: string;
  updated_by?: string;
}

export interface SkillToolParameter {
  type?: string;
  format?: string;
  description?: string;
  enum?: unknown[];
  minimum?: number;
  maximum?: number;
  minLength?: number;
  maxLength?: number;
  minItems?: number;
  maxItems?: number;
}

export interface SkillToolCatalogItem {
  name: string;
  short_description: string;
  description: string;
  input_schema: {
    type?: string;
    required?: string[];
    properties?: Record<string, SkillToolParameter>;
    anyOf?: Array<{ required?: string[] }>;
  };
  read_only: boolean;
}

export interface SkillToolCatalogGroup {
  object: string;
  tools: SkillToolCatalogItem[];
}

export interface ExpertCatalogItem {
  id: string;
  scope_id: string;
  source: 'built-in' | 'user';
  name: string;
  description: string;
  tags: string[];
  config: Record<string, unknown>;
  status: string;
  created_by?: string;
  updated_by?: string;
}

export interface ExpertGroupCatalogItem {
  id: string;
  scope_id: string;
  source: 'built-in' | 'user';
  name: string;
  description: string;
  tags: string[];
  config: Record<string, unknown>;
  status: string;
  created_by?: string;
  updated_by?: string;
}

export interface SkillDocument {
  frontmatter: {
    name: string;
    description: string;
    license?: string;
    compatibility?: string;
    metadata?: Record<string, string>;
    allowed_tools?: string;
    fields: Record<string, unknown>;
  };
  body: string;
  content_sha256: string;
}
export interface SkillFile {
  path: string;
  size: number;
  sha256: string;
}
export interface SkillPackageIssue {
  severity: 'error' | 'warning';
  path: string;
  code: string;
  message: string;
}
export interface SkillPackage {
  root: string;
  document: SkillDocument;
  files: SkillFile[];
  issues: SkillPackageIssue[];
  sha256: string;
}
export interface ExtractedSkillPackage {
  root: string;
  files: { path: string; content: string }[];
}
export interface SkillImportSelection {
  root: string;
  skill_id?: string;
  name?: string;
  description?: string;
  objects?: string[];
  tags?: string[];
}
export interface SkillVersion {
  id: string;
  skill_id: string;
  source_version_id?: string;
  version: number;
  document: SkillDocument;
  content_sha256: string;
  origin: string;
  release_note?: string;
  issues: SkillPackageIssue[];
  files: SkillFile[];
  status: string;
  created_by?: string;
  updated_by?: string;
  published_by?: string;
  created_at: string;
  published_at?: string;
}

export interface ExpertVersion {
  id: string;
  expert_id: string;
  version: number;
  config: Record<string, unknown>;
  status: string;
  created_by?: string;
  updated_by?: string;
  created_at: string;
  published_at?: string;
}

export interface ExpertGroupMember {
  position: number;
  expert_id: string;
  expert_version_id: string;
  responsibility: string;
}

export interface ExpertGroupVersion {
  id: string;
  group_id: string;
  version: number;
  config: Record<string, unknown>;
  members: ExpertGroupMember[];
  status: string;
  created_by?: string;
  updated_by?: string;
  created_at: string;
  published_at?: string;
}

export interface InspectionTask {
  last_run?: Pick<InspectionRun, 'id' | 'window_start' | 'status'>;
  revision: number;
  id: string;
  provider_id?: string;
  model_name?: string;
  scope_id: string;
  name: string;
  description?: string;
  cron: string;
  status: string;
  target_scope_ids: string[];
  target_resource_ids: string[];
  target_application_ids: string[];
  labels: Record<string, string>;
  expert_id?: string;
  expert_version_id?: string;
  expert_group_id?: string;
  expert_group_version_id?: string;
  skill_id?: string;
  skill_version_id?: string;
  timeout_seconds: number;
  retries: number;
  collaboration?: number;
  max_tool_calls: number;
  max_tokens: number;
  created_by?: string;
  updated_by?: string;
}
export interface InspectionDebugStep {
  type: string;
  text: string;
  sequence?: number;
  at?: string;
  tool?: string;
  iteration?: number;
  call_id?: string;
  duration_ms?: number;
  input?: string;
  output?: string;
  provider?: string;
  input_tokens?: number;
  output_tokens?: number;
  has_tool_calls?: boolean;
}
export interface InspectionDebugProgress {
  executor_name?: string;
  cursor?: string;
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled';
  steps: InspectionDebugStep[];
  event?: Omit<InspectionEvent, 'trigger' | 'notification_status'> & {
    trigger: 'debug';
  };
  content?: string;
  error_message?: string;
  error_code?: string;
}

export interface InspectionRun {
  collaboration?: number;
  summary?: boolean;
  executor_name?: string;
  triggered_by?: string;
  id: string;
  task_id: string;
  task_name?: string;
  scope_id: string;
  trigger: string;
  status: string;
  window_start: string;
  report_attempt?: number;
  attempts?: {
    attempt: number;
    error_code: string;
    completed_at: string;
    target_states?: CheckTarget[];
    execution_ids?: string[];
    evidence_ids?: string[];
    tool_call_count: number;
    estimated?: boolean;
    total_tokens: number;
    unchecked?: string[];
    result_level?: string;
  }[];
  content?: string;
  unchecked?: string[];
  evidence?: string;
  knowledge?: string;
  reason?: string;
  execution_ids?: string[];
  evidence_ids?: string[];
  target_states?: CheckTarget[];
  result_level: 'info' | 'notice' | 'warning' | 'critical';
  tool_call_count?: number;
  estimated?: boolean;
  total_tokens?: number;
  partial?: boolean;
  error_code?: string;
  error_message?: string;
}

export interface InspectionEvent {
  pid: string;
  project: string;
  gid: string;
  team: string;
  id: string;
  tid: string;
  task: string;
  labels: Record<string, string>;
  sid: string;
  scope: 'platform' | 'team' | 'project';
  sname: string;
  trigger: 'schedule' | 'manual';
  uid: string;
  actor: string;
  ctime: string;
  duration: number;
  status: 'succeeded';
  level: InspectionRun['result_level'];
  unchecked: string[];
  content: string;
  evidence: string;
  knowledge: string;
  reason: string;
  notification_status:
    | 'unmatched'
    | 'skipped'
    | 'pending'
    | 'sending'
    | 'sent'
    | 'partial_failed'
    | 'failed';
}

export interface ObservabilityRecord {
  id: string;
  kind: 'diagnosis' | 'inspection' | 'workflow' | string;
  scope_id: string;
  title: string;
  status: string;
  created_at: string;
  started_at?: string;
  completed_at?: string;
  execution_id?: string;
}

export interface ObservabilityStep {
  id: string;
  parent_id?: string;
  execution_id?: string;
  call_id?: string;
  evidence_id?: string;
  sequence?: number;
  parallel?: boolean;
  kind: string;
  name: string;
  status?: string;
  started_at?: string;
  completed_at?: string;
  duration_ms?: number;
  input?: unknown;
  output?: unknown;
  error?: string;
  metadata?: Record<string, unknown>;
}

export interface ObservabilityDetail {
  record: ObservabilityRecord;
  steps: ObservabilityStep[];
}

export interface ObservabilityExecutionPage extends ListResult<ObservabilityRecord> {
  boundary?: string;
  total: number;
  summary: {
    total: number;
    succeeded: number;
    failed: number;
    active: number;
    average_duration_ms: number;
    kind_counts: Record<string, number>;
  };
}

export interface InspectionRuleCondition {
  join_with_previous?: 'all' | 'any';
  field: Exclude<keyof InspectionEvent, 'notification_status'>;
  label_key?: string;
  operator:
    | 'equals'
    | 'not_equals'
    | 'contains'
    | 'not_contains'
    | 'prefix'
    | 'suffix'
    | 'gt'
    | 'gte'
    | 'lt'
    | 'lte';
  values: string[];
  value_match: 'all' | 'any';
}

export interface NotificationSchedule {
  days: (
    | 'workday'
    | 'non_workday'
    | 'everyday'
    | 'weekly'
    | 'monthly'
    | 'specific_date'
  )[];
  dates: string[];
  day_numbers: number[];
  ranges: { start: string; end: string }[];
}

export interface InspectionNotificationRule {
  valid_from?: string;
  valid_until?: string;
  labels?: Record<string, string>;
  target_count?: number;
  id: string;
  scope_id: string;
  name: string;
  status: 'active' | 'disabled';
  conditions: InspectionRuleCondition[];
  active_days: NotificationSchedule['days'];
  active_day_numbers?: number[];
  exception_schedule?: Partial<NotificationSchedule>;
  active_dates: string[];
  active_ranges: NotificationSchedule['ranges'];
  revision: number;
  targets: {
    enabled: boolean;
    recipients: string[];
    tags?: Record<string, string>;
    channel_id: string;
    subject_template: string;
    body_template: string;
    body_format: 'plain' | 'markdown' | 'html';
  }[];
  inherited?: boolean;
  created_by?: string;
  updated_by?: string;
}
export interface DeliveryAttempt {
  number: number;
  started_at?: string;
  completed_at?: string;
  channel_name?: string;
  channel_kind?: string;
  targets?: string[];
  error?: string;
}
export interface EventNotificationRecord extends Omit<
  NotificationRecord,
  'subject' | 'message'
> {
  config_version: number;
  target_position: number;
  interruptions: number;
  rule_id: string;
  rule_name: string;
  conditions: InspectionRuleCondition[];
  channel_kind: string;
  attempts: DeliveryAttempt[];
}
export interface EventNotifications {
  can_redispatch?: boolean;
  notification_status: InspectionEvent['notification_status'];
  skip_reason: string;
  total: number;
  failed: number;
  items: EventNotificationRecord[];
}
export interface NotificationRecord {
  scope_id: string;
  retry_attempt?: number;
  id: string;
  run_id: string;
  channel_id: string;
  channel_name: string;
  status: string;
  subject: string;
  message: string;
  error_message?: string;
  created_at: string;
  completed_at?: string;
}
export interface InspectionSummary {
  latest_event_id?: string;
  last_runs?: Record<string, InspectionTask['last_run'] | null>;
  today_start?: string;
  tomorrow_start?: string;
  task_count: number;
  active_task_count: number;
  today_queued_runs: number;
  today_run_count: number;
  today_succeeded_runs: number;
  today_failed_runs: number;
  today_event_count: number;
  event_count_24h: number;
}
export interface NotificationSummary {
  channels: number;
  active_channels: number;
  tested_channels: number;
  healthy_channels: number;
  rules: number;
  active_rules: number;
  deliveries: { completed: number; succeeded: number } | null;
}

export type NotificationAccess = Partial<
  Record<
    | 'notification:read'
    | 'notification:channel:manage'
    | 'notification:channel:use'
    | 'notification:rule:manage'
    | 'notification:test'
    | 'notification:delivery:read'
    | 'notification:retry',
    string[]
  >
>;
export interface NotificationChannel {
  last_connection_test?: {
    status: 'succeeded' | 'failed';
    message: string;
    latency_ms: number;
    checked_at: string;
  };
  revision: number;
  rate_limit_per_minute: number;
  id: string;
  scope_id: string;
  name: string;
  kind: string;
  config?: Record<string, string>;
  config_version?: number;
  status: string;
  labels: Record<string, string>;
  inherited?: boolean;
  created_by?: string;
  updated_by?: string;
}
export interface NotificationProviderField {
  name: string;
  label: string;
  type: string;
  required: boolean;
  secret: boolean;
}
export interface NotificationProvider {
  tls_endpoint?: string;
  kind: string;
  name: string;
  source_version: string;
  supported: boolean;
  fields: NotificationProviderField[];
  max_payload_bytes: number;
  rate_limiting: boolean;
}
export interface MCPSnapshot {
  id: string;
  server_resource_id: string;
  scope_id: string;
  protocol_version: string;
  server_name: string;
  server_version: string;
  content_hash: string;
  tools: Array<{
    name: string;
    description: string;
    input_schema: Record<string, unknown>;
  }>;
  status: string;
  error_message?: string;
  created_at: string;
  untrusted: true;
  latency_ms?: number;
}

export type DiagnosisStatus =
  | 'queued'
  | 'planning'
  | 'collecting'
  | 'analyzing'
  | 'answering'
  | 'succeeded'
  | 'failed'
  | 'cancelled';

export interface DiagnosisSession {
  id: string;
  collaboration?: number;
  scope_id: string;
  provider_id?: string;
  model_name?: string;
  application_ids?: string[];
  actor_user_id?: string;
  scope_shared?: boolean;
  status: DiagnosisStatus;
  title: string;
  error_code: string;
  error_message: string;
  started_at: string;
  completed_at?: string;
  created_at: string;
  updated_at: string;
}

export interface DiagnosisTarget {
  session_id: string;
  resource_id: string;
  created_at: string;
}

export type DiagnosisCapabilityOption = {
  id: string;
  name: string;
  description: string;
  tags: string[];
};
export type DiagnosisMessageInput = Pick<
  DiagnosisMessage,
  | 'content'
  | 'skill_id'
  | 'expert_id'
  | 'expert_group_id'
  | 'links'
  | 'attachments'
> & { guide?: boolean };

export interface DiagnosisMessage {
  guidance_for?: string;
  partial?: boolean;
  id: string;
  session_id: string;
  role: 'user' | 'assistant' | 'system';
  content: string;
  skill_id?: string;
  skill_version_id?: string;
  expert_id?: string;
  expert_version_id?: string;
  expert_group_id?: string;
  expert_group_version_id?: string;
  links?: string[];
  attachments?: DiagnosisAttachment[];
  created_at: string;
}

export interface DiagnosisAttachment {
  name: string;
  media_type?: string;
  content: string;
}

export interface DiagnosisEvidence {
  id: string;
  session_id: string;
  run_id?: string;
  target_resource_id?: string;
  source_resource_id?: string;
  capability: string;
  collected_at: string;
  window_start?: string;
  window_end?: string;
  content_hash: string;
  summary: Record<string, unknown>;
  content?: unknown;
  partial: boolean;
  untrusted: boolean;
  created_at: string;
}

export interface DiagnosisRun {
  id: string;
  target_states?: CheckTarget[];
  collaboration?: number;
  session_id: string;
  sequence: number;
  question_message_id?: string;
  attempt?: number;
  causal_chain_status?:
    'not_started' | 'queued' | 'running' | 'succeeded' | 'failed';
  answer_message_id?: string;
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled';
  started_at?: string;
  completed_at?: string;
}

export interface CheckTarget {
  resource_id: string;
  targets?: string[];
  status: string;
  tool_calls: number;
  error_code?: string;
  execution_id?: string;
  evidence_ids?: string[];
}

export interface ExecutionEvidence {
  id: string;
  execution_id: string;
  evidence_type: string;
  source: string;
  status: string;
  error_code?: string;
  summary: string;
  knowledge_base_id?: string;
  document_id?: string;
  document_title?: string;
  source_uri?: string;
  content?: unknown;
}

export interface DiagnosisCausalNode {
  id: string;
  kind: 'cause' | 'mechanism' | 'effect' | 'exclusion' | 'unknown';
  statement: string;
  status: 'confirmed' | 'likely' | 'unverified' | 'refuted';
  confidence: number;
  evidence_ids: string[];
  observation_ids: string[];
}

export interface DiagnosisCausalLink {
  from: string;
  to: string;
  relation:
    'causes' | 'contributes_to' | 'explains' | 'contradicts' | 'rules_out';
  statement?: string;
  status: 'confirmed' | 'likely' | 'unverified' | 'refuted';
  confidence: number;
  evidence_ids: string[];
  observation_ids: string[];
}

export interface DiagnosisCausalChain {
  id: string;
  session_id: string;
  run_id: string;
  status: 'complete' | 'partial';
  summary: string;
  nodes: DiagnosisCausalNode[];
  links: DiagnosisCausalLink[];
  created_at: string;
}

export interface DiagnosisReport {
  run_id?: string;
  id: string;
  session_id: string;
  status: string;
  conclusion: string;
  recommendations: string[];
  evidence_ids: string[];
  created_at: string;
}

export interface DiagnosisSnapshot {
  history_revision?: number;
  before_sequence?: number;
  evidence_next?: string;
  session: DiagnosisSession;
  targets: DiagnosisTarget[];
  messages: DiagnosisMessage[];
  queued_messages?: DiagnosisMessage[];
  evidence: DiagnosisEvidence[];
  runs: DiagnosisRun[];
  causal_chains: DiagnosisCausalChain[];
  report?: DiagnosisReport;
  events?: DiagnosisEvent[];
}

export interface DiagnosisEvent {
  id: number;
  session_id: string;
  type: string;
  payload: Record<string, unknown>;
  created_at: string;
}

export interface DiagnosisInvestigationTask {
  task_ref: string;
  objective: string;
  reason: string;
  expected: string;
  targets: Array<{
    ref: string;
    name: string;
    kind: string;
    application?: string;
    locator?: Record<string, unknown>;
  }>;
  expert: string;
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled';
  tools: string[];
  evidence_ids: string[];
  result: {
    facts: string[];
    inferences: string[];
    unchecked: string[];
    suggestions: string[];
  };
  started_at: string;
  completed_at?: string;
}

export interface Group {
  member_ids?: string[];
  id: string;
  scope_id: string;
  name: string;
  description: string;
  status: string;
  created_at: string;
  updated_at: string;
  created_by?: string;
  updated_by?: string;
}

export interface RoleDefinition {
  id: string;
  name: string;
  scope_type: string;
  builtin: boolean;
  permissions: string[];
}

export interface RoleBinding {
  id: string;
  subject_type: string;
  subject_id: string;
  role_id: string;
  role_name: string;
  scope_id: string;
  scope_type: string;
  created_at: string;
}

export interface CreateUserResult {
  user: User;
  bindings: RoleBinding[];
  one_time_password: string;
}

export interface ResourceRoleDefinition {
  id: string;
  name: string;
  builtin: boolean;
  permissions: string[];
}

export interface ResourceRoleBinding {
  id: string;
  subject_type: string;
  subject_id: string;
  role_id: string;
  role_name: string;
  resource_id: string;
  resource_name: string;
  resource_kind: string;
  scope_id: string;
  created_at: string;
}

export interface ApiErrorShape {
  code: string;
  type?: string;
  message: string;
  request_id?: string;
}

export class ApiError extends Error {
  status: number;
  code: string;
  type?: string;
  requestId?: string;

  constructor(status: number, detail: ApiErrorShape) {
    super(detail.message);
    this.name = 'ApiError';
    this.status = status;
    this.code = detail.code;
    this.type = detail.type;
    this.requestId = detail.request_id;
  }
}

const API_UNAVAILABLE_MESSAGE =
  '无法连接到 OpsSeek API，请确认后端服务已启动且代理或网络配置正确。';

let refreshPromise: Promise<boolean> | null = null;

async function refreshSession(): Promise<boolean> {
  if (!refreshPromise) {
    refreshPromise = fetch(appURL('api/v1/auth/refresh'), {
      method: 'POST',
      credentials: 'include'
    })
      .then((response) => response.ok)
      .catch(() => false)
      .finally(() => {
        refreshPromise = null;
      });
  }
  return refreshPromise;
}

export async function request<T>(
  path: string,
  init: RequestInit = {},
  retry = true,
  responseType: 'json' | 'blob' = 'json'
): Promise<T> {
  const headers = new Headers(init.headers);
  if (
    init.body &&
    !(typeof FormData !== 'undefined' && init.body instanceof FormData) &&
    !headers.has('Content-Type')
  ) {
    headers.set('Content-Type', 'application/json');
  }
  headers.set(
    'Accept',
    responseType === 'blob' ? 'application/octet-stream' : 'application/json'
  );
  let response: Response;
  try {
    response = await fetch(appURL(path), {
      ...init,
      headers,
      credentials: 'include'
    });
  } catch (error) {
    if (error instanceof Error && error.name === 'AbortError') throw error;
    throw new ApiError(0, {
      code: 'E0045',
      message: API_UNAVAILABLE_MESSAGE
    });
  }

  if (response.status === 401 && retry && !path.includes('/auth/')) {
    if (await refreshSession()) {
      return request<T>(path, init, false, responseType);
    }
  }

  if (!response.ok) {
    let detail: ApiErrorShape = {
      code: 'E0045',
      message: `Request failed (${response.status})`
    };
    try {
      const body = (await response.json()) as { error?: ApiErrorShape };
      if (body.error) detail = body.error;
    } catch {
      // Keep the status-based fallback when the server did not return JSON.
    }
    throw new ApiError(response.status, detail);
  }
  if (response.status === 204) return undefined as T;
  if (responseType === 'blob') return (await response.blob()) as T;
  return (await response.json()) as T;
}

export async function uploadWithProgress<T>(
  path: string,
  body: FormData,
  onProgress: (percent: number) => void,
  retry = true
): Promise<T> {
  const response = await new Promise<{ status: number; body: string }>(
    (resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open('POST', appURL(path).toString());
      xhr.withCredentials = true;
      xhr.setRequestHeader('Accept', 'application/json');
      xhr.upload.onprogress = (event) => {
        if (!event.lengthComputable || event.total <= 0) return;
        onProgress(
          Math.min(100, Math.round((event.loaded / event.total) * 100))
        );
      };
      xhr.onload = () =>
        resolve({ status: xhr.status, body: xhr.responseText });
      xhr.onerror = () =>
        reject(
          new ApiError(0, {
            code: 'E0045',
            message: API_UNAVAILABLE_MESSAGE
          })
        );
      xhr.send(body);
    }
  );

  if (response.status === 401 && retry && !path.includes('/auth/')) {
    if (await refreshSession()) {
      return uploadWithProgress<T>(path, body, onProgress, false);
    }
  }

  if (response.status < 200 || response.status >= 300) {
    let detail: ApiErrorShape = {
      code: 'E0045',
      message: `Request failed (${response.status})`
    };
    try {
      const parsed = JSON.parse(response.body) as { error?: ApiErrorShape };
      if (parsed.error) detail = parsed.error;
    } catch {
      // Keep the status-based fallback when the server did not return JSON.
    }
    throw new ApiError(response.status, detail);
  }
  return response.body ? (JSON.parse(response.body) as T) : (undefined as T);
}

export async function uploadWithProgressEvents<T>(
  path: string,
  body: FormData,
  onProgress: (percent: number) => void,
  onPhase: (phase: string) => void,
  signal?: AbortSignal,
  retry = true
): Promise<T> {
  const response = await new Promise<{
    status: number;
    body: string;
    result?: T;
    receivedResult: boolean;
    error?: ApiErrorShape;
    parseFailed: boolean;
  }>((resolve, reject) => {
    signal?.throwIfAborted();
    const xhr = new XMLHttpRequest();
    const abort = () => xhr.abort();
    xhr.onabort = () => reject(new DOMException('上传已取消', 'AbortError'));
    xhr.onloadend = () => signal?.removeEventListener('abort', abort);
    let offset = 0;
    let remainder = '';
    let result: T | undefined;
    let receivedResult = false;
    let error: ApiErrorShape | undefined;
    let parseFailed = false;
    const readEvents = (complete = false) => {
      const lines = (remainder + xhr.responseText.slice(offset)).split('\n');
      offset = xhr.responseText.length;
      remainder = lines.pop() ?? '';
      if (complete && remainder.trim()) lines.push(remainder);
      if (complete) remainder = '';
      for (const line of lines) {
        if (!line.trim()) continue;
        try {
          const event = JSON.parse(line) as {
            phase?: string;
            result?: T;
            error?: ApiErrorShape;
          };
          if (event.phase) onPhase(event.phase);
          if (event.error) error = event.error;
          if (Object.prototype.hasOwnProperty.call(event, 'result')) {
            result = event.result;
            receivedResult = true;
          }
        } catch {
          parseFailed = true;
        }
      }
    };

    xhr.open('POST', appURL(path).toString());
    xhr.withCredentials = true;
    xhr.setRequestHeader('Accept', 'application/x-ndjson');
    xhr.upload.onprogress = (event) => {
      if (!event.lengthComputable || event.total <= 0) return;
      onProgress(Math.min(100, Math.round((event.loaded / event.total) * 100)));
    };
    xhr.onprogress = () => readEvents();
    xhr.onload = () => {
      readEvents(true);
      resolve({
        status: xhr.status,
        body: xhr.responseText,
        result,
        receivedResult,
        error,
        parseFailed
      });
    };
    xhr.onerror = () =>
      reject(
        new ApiError(0, {
          code: 'E0045',
          message: API_UNAVAILABLE_MESSAGE
        })
      );
    signal?.addEventListener('abort', abort, { once: true });
    xhr.send(body);
  });

  if (response.status === 401 && retry && !path.includes('/auth/')) {
    if (await refreshSession()) {
      return uploadWithProgressEvents<T>(
        path,
        body,
        onProgress,
        onPhase,
        signal,
        false
      );
    }
  }

  if (response.status < 200 || response.status >= 300) {
    let detail: ApiErrorShape = {
      code: 'E0045',
      message: `Request failed (${response.status})`
    };
    try {
      const parsed = JSON.parse(response.body) as { error?: ApiErrorShape };
      if (parsed.error) detail = parsed.error;
    } catch {
      // Keep the status-based fallback when the server did not return JSON.
    }
    throw new ApiError(response.status, detail);
  }
  if (response.error) throw new ApiError(400, response.error);
  if (response.receivedResult) return response.result as T;
  if (response.parseFailed) {
    throw new ApiError(200, {
      code: 'E0045',
      message: '上传响应格式无效。'
    });
  }
  return response.body ? (JSON.parse(response.body) as T) : (undefined as T);
}

const json = (body: unknown): RequestInit => ({
  method: 'POST',
  body: JSON.stringify(body)
});
const patch = (body: unknown): RequestInit => ({
  method: 'PATCH',
  body: JSON.stringify(body)
});

interface DraftConnectionInputs {
  docker: {
    daemon_type?: 'dockerd' | 'containerd';
    namespace?: string;
    host: string;
    timeout?: number | string;
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    skip_tls_verify?: boolean;
  };
  kubernetes: {
    kubeconfig?: string;
    server?: string;
    ca?: string;
    token?: string;
    client_cert?: string;
    client_key?: string;
    context?: string;
    skip_tls_verify?: boolean;
  };
  host: {
    host?: string;
    port?: number;
    username?: string;
    auth_method?: string;
    password?: string;
    private_key?: string;
    passphrase?: string;
    known_hosts?: string;
    timeout_seconds?: number;
  };
  postgresql: {
    host: string;
    port: number;
    database: string;
    username: string;
    password: string;
    timeout_seconds?: number;
  };
  redis: {
    host: string;
    port: number;
    database: number;
    username: string;
    password: string;
    timeout_seconds?: number;
  };
  tongrds: DraftConnectionInputs['redis'];
  nacos: {
    host: string;
    username?: string;
    password?: string;
    access_token?: string;
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    tls_insecure?: boolean;
    timeout_seconds?: number;
  };
  mysql: DraftConnectionInputs['postgresql'];
  mongodb: {
    host: string;
    port: number;
    database?: string;
    username: string;
    password: string;
    timeout_seconds?: number;
  };
  oracle: {
    host: string;
    port: number;
    service_name?: string;
    sid?: string;
    username: string;
    password: string;
    timeout_seconds?: number;
    tls?: boolean;
  };
  oceanbase: {
    host: string;
    port: number;
    mode: 'mysql' | 'oracle';
    database?: string;
    service_name?: string;
    username: string;
    password: string;
    timeout_seconds?: number;
  };
  rabbitmq: {
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    url: string;
    username?: string;
    password?: string;
    timeout_seconds?: number;
    tls_insecure?: boolean;
  };
  nats: {
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    url: string;
    monitoring_url?: string;
    username?: string;
    password?: string;
    token?: string;
    timeout_seconds?: number;
    tls_insecure?: boolean;
  };
  minio: {
    endpoint: string;
    access_key?: string;
    secret_key?: string;
    session_token?: string;
    region?: string;

    tls_insecure?: boolean;
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    timeout_seconds?: number;
  };
  kafka: {
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    brokers: string[];
    username?: string;
    password?: string;
    tls_insecure?: boolean;
    tls_server_name?: string;
    timeout_seconds?: number;
  };
  rocketmq: {
    namesrv_addrs: string[];
    broker_addr?: string;
    access_key?: string;
    secret_key?: string;
    namespace?: string;
    timeout_seconds?: number;
  };
  elasticsearch: {
    url: string;
    username?: string;
    password?: string;
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    tls_insecure?: boolean;
    timeout_seconds?: number;
  };
  prometheus: {
    url: string;
    tenant_id?: string;
    username?: string;
    password?: string;
    token?: string;
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    tls_insecure?: boolean;
    timeout_seconds?: number;
  };
  loki: DraftConnectionInputs['prometheus'];
  tempo: DraftConnectionInputs['prometheus'];
  jaeger: DraftConnectionInputs['prometheus'];
  skywalking: DraftConnectionInputs['prometheus'];
  alertmanager: DraftConnectionInputs['prometheus'];
}

async function requestItems<T>(path: string, init?: RequestInit): Promise<T[]> {
  return (await request<ListResult<T>>(path, init)).items;
}

export interface ExecutionFilters {
  q?: string;
  channel?: string;
  model?: string;
  engine?: string;
  kinds?: string[];
  status?: string;
  from?: string;
  to?: string;
  recentSeconds?: number;
  cursor?: string;
  through?: string;
}

function executionSearchParams(scopeId: string, options: ExecutionFilters) {
  const params = new URLSearchParams({
    scope_id: scopeId,
    limit: '30'
  });
  if (options.cursor) params.set('cursor', options.cursor);
  if (options.through) params.set('through', options.through);
  if (options.q?.trim()) params.set('q', options.q.trim());
  for (const kind of options.kinds ?? []) params.append('kind', kind);
  if (options.status) params.set('status', options.status);
  if (options.channel?.trim()) params.set('channel', options.channel.trim());
  if (options.model?.trim()) params.set('model', options.model.trim());
  if (options.engine?.trim()) params.set('engine', options.engine.trim());
  if (options.from) params.set('from', options.from);
  if (options.to) params.set('to', options.to);
  if (options.recentSeconds)
    params.set('recent_seconds', String(options.recentSeconds));
  return params;
}

function listWorkspaceResources(
  scopeId: string,
  page: number,
  pageSize: number,
  {
    kind = '',
    query = '',
    form = '',
    search = {},
    includeChecks = false
  }: {
    kind?: string;
    query?: string;
    form?: string;
    search?: Record<string, string>;
    includeChecks?: boolean;
  } = {}
) {
  if (!scopeId) throw new Error('请选择资源范围。');
  const params = new URLSearchParams({
    workspace_scope_id: scopeId,
    page: String(page),
    page_size: String(pageSize)
  });
  if (includeChecks) params.set('include_checks', 'true');
  if (kind) params.set('kind', kind);
  if (query.trim()) params.set('q', query.trim());
  if (form) params.set('form', form);
  for (const [key, value] of Object.entries(search)) {
    if (value.trim()) params.set(`search_${key}`, value.trim());
  }
  return request<ListResult<Resource>>(`api/v1/resources?${params}`);
}

function topologyPosition({ x, y }: { x: number; y: number }) {
  if (!Number.isFinite(x) || !Number.isFinite(y))
    throw new Error('节点坐标无效，请重新拖拽');
  return { x: Math.round(x), y: Math.round(y) };
}

export const api = {
  mockError: (number?: number) =>
    request<never>(
      number === undefined
        ? 'api/v1/mock/errors'
        : `api/v1/mock/errors?number=${encodeURIComponent(number)}`,
      {},
      false
    ),
  bootstrapStatus: () =>
    request<{ required: boolean }>('api/v1/auth/bootstrap', {}, false),
  bootstrapAdmin: (password: string) =>
    request<void>('api/v1/auth/bootstrap', json({ password }), false),
  me: () => request<User>('api/v1/auth/me'),
  sessionContext: () => request<SessionContext>('api/v1/auth/me/context'),
  updateProfile: (
    body: Partial<{ name: string; email: string; phone: string }>
  ) => request<User>('api/v1/auth/me', patch(body)),
  changePassword: (body: { current_password?: string; new_password: string }) =>
    request<User>('api/v1/auth/me/password', json(body)),
  preferences: () => request<UserPreferences>('api/v1/auth/me/preferences'),
  updatePreferences: (
    body: Partial<Omit<UserPreferences, 'avatar_updated_at'>>
  ) => request<UserPreferences>('api/v1/auth/me/preferences', patch(body)),
  updateAvatar: (file: File) =>
    request<UserPreferences>('api/v1/auth/me/avatar', {
      method: 'PUT',
      headers: { 'Content-Type': file.type },
      body: file
    }),
  avatarURL: (updatedAt: string) =>
    appURL(
      `api/v1/auth/me/avatar?updated_at=${encodeURIComponent(updatedAt)}`
    ).toString(),
  login: (identifier: string, password: string) =>
    request<User>('api/v1/auth/login', json({ identifier, password }), false),
  logout: () => request<void>('api/v1/auth/logout', { method: 'POST' }, false),
  platform: () => request<Platform>('api/v1/platform'),
  teams: () =>
    fetchAllPages((page, pageSize) =>
      request<ListResult<Team>>(
        `api/v1/teams/?page=${page}&page_size=${pageSize}`
      )
    ),
  createTeam: (body: {
    name: string;
    description: string;
    icon: string;
    labels: Record<string, string>;
    owner_ids?: string[];
  }) => request<Team>('api/v1/teams/', json(body)),
  updateTeam: (id: string, body: Record<string, unknown>) =>
    request<Team>(`api/v1/teams/${id}/`, patch(body)),
  deleteTeam: (id: string, confirmationName: string) =>
    request<DeleteSummary>(`api/v1/teams/${id}/`, {
      method: 'DELETE',
      body: JSON.stringify({
        confirmation_name: confirmationName,
        cascade: true
      })
    }),
  projects: () =>
    fetchAllPages((page, pageSize) =>
      request<ListResult<Project>>(
        `api/v1/projects?page=${page}&page_size=${pageSize}`
      )
    ),
  createProject: (
    teamId: string,
    body: {
      name: string;
      id: string;
      description: string;
      icon: string;
      labels: Record<string, string>;
      importance_level: 'ITP1' | 'ITP2' | 'ITP3' | 'ITP4';
      technical_owner_ids?: string[];
      operations_owner_ids?: string[];
      applications?: Array<Record<string, unknown>>;
    }
  ) => request<Project>(`api/v1/teams/${teamId}/projects`, json(body)),
  updateProject: (id: string, body: Record<string, unknown>) =>
    request<Project>(`api/v1/projects/${id}/`, patch(body)),
  deleteProject: (id: string, confirmationName: string) =>
    request<DeleteSummary>(`api/v1/projects/${id}/`, {
      method: 'DELETE',
      body: JSON.stringify({
        confirmation_name: confirmationName,
        cascade: true
      })
    }),
  projectWorkspace: (id: string) =>
    request<ProjectWorkspace>(`api/v1/projects/${id}/workspace`),
  projectWorkspaceEndpoints: (id: string) =>
    request<ListResult<WorkspaceEndpoint>>(
      `api/v1/projects/${id}/workspace/endpoints`
    ),
  projectTopology: (id: string) =>
    request<ProjectTopology>(`api/v1/projects/${id}/topology`),
  addProjectTopologyResource: (
    projectId: string,
    resourceId: string,
    position?: { x: number; y: number }
  ) =>
    request<void>(
      `api/v1/projects/${projectId}/topology/resources`,
      json({
        resource_id: resourceId,
        position: position && topologyPosition(position)
      })
    ),
  setProjectTopologyPosition: (
    projectId: string,
    nodeId: string,
    position: { x: number; y: number }
  ) =>
    request<void>(
      `api/v1/projects/${projectId}/topology/nodes/${nodeId}/position`,
      { ...json(topologyPosition(position)), method: 'PUT' }
    ),
  removeProjectTopologyResource: (projectId: string, resourceId: string) =>
    request<void>(
      `api/v1/projects/${projectId}/topology/resources/${resourceId}`,
      { method: 'DELETE' }
    ),
  createProjectTopologyAnnotation: (
    projectId: string,
    body: {
      project_name?: string;
      application_name?: string;
      endpoint?: string;
      description?: string;
      dependency_source_application_id?: string;
    }
  ) =>
    request<ProjectTopology['nodes'][number]>(
      `api/v1/projects/${projectId}/topology/annotations`,
      json(body)
    ),
  deleteProjectTopologyAnnotation: (projectId: string, annotationId: string) =>
    request<void>(
      `api/v1/projects/${projectId}/topology/annotations/${annotationId}`,
      { method: 'DELETE' }
    ),
  createProjectTopologyEdge: (
    projectId: string,
    body: {
      source_id: string;
      target_id: string;
      relation: string;
      metadata?: Record<string, unknown>;
    }
  ) =>
    request<ProjectTopology['edges'][number]>(
      `api/v1/projects/${projectId}/topology/edges`,
      json(body)
    ),
  updateProjectTopologyEdge: (
    projectId: string,
    edgeId: string,
    direction: DependencyDirection
  ) =>
    request<void>(
      `api/v1/projects/${projectId}/topology/edges/${edgeId}`,
      patch({ direction })
    ),
  deleteProjectTopologyEdge: (projectId: string, edgeId: string) =>
    request<void>(`api/v1/projects/${projectId}/topology/edges/${edgeId}`, {
      method: 'DELETE'
    }),
  applicationOptions: (projectId: string) =>
    fetchAllPages(
      (page, size) =>
        request<ListResult<Application>>(
          `api/v1/projects/${projectId}/applications?page=${page}&page_size=${size}`
        ),
      200
    ),
  diagnosisApplications: (scopeId: string) =>
    requestItems<Application>(
      `api/v1/diagnosis/applications?scope_id=${encodeURIComponent(scopeId)}`
    ),
  application: (projectId: string, id: string) =>
    request<Application>(`api/v1/projects/${projectId}/applications/${id}/`),
  createApplication: (projectId: string, body: Record<string, unknown>) =>
    request<Application>(
      `api/v1/projects/${projectId}/applications`,
      json(body)
    ),
  createApplications: (
    projectId: string,
    items: Array<Record<string, unknown>>
  ) =>
    request<ListResult<Application>>(
      `api/v1/projects/${projectId}/applications/batch`,
      json({ items })
    ),
  updateApplication: (
    projectId: string,
    id: string,
    body: Record<string, unknown>
  ) =>
    request<Application>(
      `api/v1/projects/${projectId}/applications/${id}/`,
      patch(body)
    ),
  deleteApplication: (projectId: string, id: string) =>
    request<void>(`api/v1/projects/${projectId}/applications/${id}/`, {
      method: 'DELETE'
    }),
  deleteApplicationInstance: (
    projectId: string,
    applicationId: string,
    id: string
  ) =>
    request<void>(
      `api/v1/projects/${projectId}/applications/${applicationId}/instances/${id}/`,
      { method: 'DELETE' }
    ),
  workspaceResources: (scopeId: string) =>
    fetchAllPages(
      (page, size) =>
        listWorkspaceResources(scopeId, page, size, { includeChecks: true }),
      200
    ),
  resources: listWorkspaceResources,
  kubernetesContexts: (resourceId: string) =>
    request<ListResult<{ name: string; current: boolean }>>(
      `api/v1/resources/${resourceId}/kubernetes/contexts`
    ),
  kubernetesNamespaces: (resourceId: string, context?: string) =>
    request<ListResult<{ name: string }>>(
      `api/v1/resources/${resourceId}/kubernetes/namespaces${context?.trim() ? `?context=${encodeURIComponent(context.trim())}` : ''}`
    ),
  kubernetesWorkloads: (
    resourceId: string,
    params: {
      context?: string;
      namespace: string;
      filters?: string;
      limit?: number;
    }
  ) =>
    request<{
      items: Array<{
        namespace: string;
        name: string;
        kind: string;
        replicas: number;
        ready_replicas: number;
        ready: boolean;
        phase?: string;
        restarts?: number;
        labels?: Record<string, string>;
        pods: Array<{ namespace: string; name: string; containers?: string[] }>;
      }>;
      count: number;
    }>(
      `api/v1/resources/${resourceId}/kubernetes/workloads?${params.context?.trim() ? `context=${encodeURIComponent(params.context.trim())}&` : ''}namespace=${encodeURIComponent(params.namespace)}&filters=${encodeURIComponent(params.filters ?? '')}&limit=${params.limit ?? 100}`
    ),
  applicationCandidates: (body: {
    runtime_kind: string;
    resource_ids: string[];
    keyword?: string;
    exact_identity?: string;
    namespace?: string;
    filters?: string;
  }) =>
    request<{
      items: Array<{
        key: string;
        identity: string;
        runtime_kind: string;
        name: string;
        detail?: string;
        kind?: string;
        namespace?: string;
        replicas: number;
        ready_replicas?: number;
        tooltip?: string;
        ambiguous?: boolean;
        instances: Array<{
          name: string;
          target_resource_id: string;
          selector: Record<string, unknown>;
          log_binding?: Record<string, unknown>;
          status?: string;
        }>;
      }>;
      count: number;
      truncated?: boolean;
    }>('api/v1/application-candidates', json(body)),
  contextResources: () =>
    request<ListResult<Resource>>('api/v1/resources/context'),
  resourceApplications: (id: string, signal?: AbortSignal) =>
    requestItems<ApplicationReference>(`api/v1/resources/${id}/applications`, {
      signal
    }),
  knowledgeIndex: (id: string) =>
    request<KnowledgeIndexState>(`api/v1/knowledge-bases/${id}/index`),
  rebuildKnowledgeIndex: (id: string) =>
    request<KnowledgeIndexState>(`api/v1/knowledge-bases/${id}/index`, {
      method: 'POST'
    }),
  schemas: () => requestItems<ResourceSchema>('api/v1/resources/schemas'),
  createResource: (body: Record<string, unknown>) =>
    request<Resource>('api/v1/resources', json(body)),
  updateResource: (id: string, body: Record<string, unknown>) =>
    request<Resource>(`api/v1/resources/${id}/`, patch(body)),
  deleteResource: (id: string) =>
    request<void>(`api/v1/resources/${id}/`, { method: 'DELETE' }),
  deleteResources: (ids: string[]) =>
    request<void>('api/v1/resources', {
      method: 'DELETE',
      body: JSON.stringify({ ids })
    }),
  testResourceConnection: (id: string) =>
    request<ConnectionCheck>(`api/v1/resources/${id}/connection-tests`, {
      method: 'POST'
    }),
  testResourceDraft: (
    kind: string,
    resource_id: string,
    body: Record<string, unknown>,
    clear_credential = false
  ) =>
    request<{ status: string; message: string; latency_ms: number }>(
      'api/v1/connection-tests/resource-draft',
      json({
        kind,
        resource_id,
        scope_id: body.scope_id,
        form: body.form,
        agent_ref: body.agent_ref,
        draft_id: body.draft_id,
        config: body.config,
        credential: body.credential,
        clear_credential
      })
    ),
  testDraftConnection: <K extends keyof DraftConnectionInputs>(
    kind: K,
    body: DraftConnectionInputs[K]
  ) =>
    request<{ status: string; message: string; latency_ms: number }>(
      `api/v1/connection-tests/draft?kind=${kind}`,
      json(body)
    ),
  latestResourceConnectionCheck: (id: string, signal?: AbortSignal) =>
    request<ConnectionCheck>(`api/v1/resources/${id}/connection-tests/latest`, {
      signal
    }),
  testProvider: (
    id: string,
    body: { scope_id: string; model_name: string; stream: boolean }
  ) => request<AIConnectionResult>(`api/v1/providers/${id}/test`, json(body)),
  testProviderDraft: (body: {
    provider_id?: string;
    scope_id: string;
    provider_type: string;
    protocol?: string;
    base_url: string;
    model_name: string;
    api_key?: string;
    timeout_seconds: number;
    context_window: number;
    temperature: number;
    capabilities: string[];
    stream: boolean;
  }) => request<AIConnectionResult>('api/v1/providers/test-draft', json(body)),
  availableProviders: (scopeId: string, purpose = 'general') =>
    requestItems<ProviderAvailability>(
      `api/v1/providers/available?scope_id=${encodeURIComponent(scopeId)}&purpose=${encodeURIComponent(purpose)}`
    ),
  providerBindings: (scopeId: string) =>
    requestItems<{ scope_id: string; provider_id: string; tag: string }>(
      `api/v1/scopes/${encodeURIComponent(scopeId)}/provider-bindings`
    ),
  setProviderBinding: (scopeId: string, purpose: string, providerId: string) =>
    request(
      `api/v1/scopes/${encodeURIComponent(scopeId)}/provider-bindings/${encodeURIComponent(purpose)}`,
      {
        method: 'PUT',
        body: JSON.stringify({ provider_id: providerId })
      }
    ),
  removeProviderBinding: (scopeId: string, purpose: string) =>
    request<void>(
      `api/v1/scopes/${encodeURIComponent(scopeId)}/provider-bindings/${encodeURIComponent(purpose)}`,
      { method: 'DELETE' }
    ),
  skillVersions: (skillId: string) =>
    requestItems<SkillVersion>(`api/v1/skills/${skillId}/versions`),
  skillToolCatalog: () =>
    request<ListResult<SkillToolCatalogGroup>>('api/v1/skill-tool-catalog'),
  capabilityReferences: (
    kind: 'skills' | 'experts' | 'expert-groups',
    id: string,
    versionId = ''
  ) =>
    requestItems<{ kind: string; id: string; name: string }>(
      `api/v1/${kind}/${id}/references?version_id=${encodeURIComponent(versionId)}`
    ),
  deleteCapability: (
    kind: 'skills' | 'experts' | 'expert-groups',
    id: string,
    versionId = ''
  ) =>
    request<void>(
      `api/v1/${kind}/${id}${versionId ? `/versions/${versionId}` : ''}`,
      { method: 'DELETE' }
    ),
  skillVersion: (versionId: string) =>
    request<SkillVersion>(`api/v1/skill-versions/${versionId}`),
  skillFile: (versionId: string, path: string, signal?: AbortSignal) =>
    request<Blob>(
      `api/v1/skill-versions/${versionId}/file?path=${encodeURIComponent(path)}`,
      { signal },
      true,
      'blob'
    ),
  exportSkill: (versionId: string) =>
    request<Blob>(
      `api/v1/skill-versions/${versionId}/export`,
      {},
      true,
      'blob'
    ),
  previewSkillImport: (scopeId: string, body: FormData, signal?: AbortSignal) =>
    request<ListResult<SkillPackage>>(
      `api/v1/skills/import/preview?scope_id=${encodeURIComponent(scopeId)}`,
      { method: 'POST', body, signal }
    ),
  extractSkillImport: (scopeId: string, body: FormData, signal?: AbortSignal) =>
    request<{ item: ExtractedSkillPackage }>(
      `api/v1/skills/import/extract?scope_id=${encodeURIComponent(scopeId)}`,
      { method: 'POST', body, signal }
    ),
  importSkills: (scopeId: string, body: FormData) =>
    request<ListResult<SkillVersion>>(
      `api/v1/skills/import?scope_id=${encodeURIComponent(scopeId)}`,
      { method: 'POST', body }
    ),
  copySkill: (versionId: string, scopeId: string, name: string) =>
    request<SkillVersion>(
      `api/v1/skill-versions/${versionId}/copy`,
      json({ scope_id: scopeId, name })
    ),
  deleteSkill: (skillId: string) =>
    request<void>(`api/v1/skills/${skillId}`, { method: 'DELETE' }),
  updateSkill: (
    skillId: string,
    body: {
      status?: string;
    }
  ) =>
    request<SkillCatalogItem>(`api/v1/skills/${skillId}`, {
      ...json(body),
      method: 'PATCH'
    }),
  disableSkillVersion: (skillId: string, versionId: string) =>
    request<SkillVersion>(
      `api/v1/skills/${skillId}/versions/${versionId}/disable`,
      { method: 'POST' }
    ),
  createSkillVersion: (skillId: string, body: Record<string, unknown>) =>
    request<SkillVersion>(`api/v1/skills/${skillId}/versions`, json(body)),
  updateSkillVersion: (
    skillId: string,
    versionId: string,
    body: Record<string, unknown>
  ) =>
    request<SkillVersion>(
      `api/v1/skills/${skillId}/versions/${versionId}`,
      patch(body)
    ),
  publishSkillVersion: (skillId: string, versionId: string, releaseNote = '') =>
    request<SkillVersion>(
      `api/v1/skills/${skillId}/versions/${versionId}/publish`,
      { ...json({ release_note: releaseNote }), method: 'POST' }
    ),
  providers: (scopeId: string) =>
    request<ListResult<Provider>>(
      `api/v1/providers?scope_id=${encodeURIComponent(scopeId)}`
    ),
  createProvider: (body: {
    scope_id: string;
    name: string;
    status?: string;
    config: ProviderConfig;
    api_key?: string;
  }) =>
    request<Provider>('api/v1/providers', {
      method: 'POST',
      body: JSON.stringify(body)
    }),
  updateProvider: (
    id: string,
    body: {
      scope_id?: string;
      name?: string;
      status?: string;
      config?: Partial<ProviderConfig>;
      api_key?: string;
    }
  ) =>
    request<Provider>(`api/v1/providers/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(body)
    }),
  deleteProvider: (id: string) =>
    request<void>(`api/v1/providers/${encodeURIComponent(id)}`, {
      method: 'DELETE'
    }),
  engines: (scopeId: string) =>
    request<ListResult<EngineCatalogItem>>(
      `api/v1/engines?scope_id=${encodeURIComponent(scopeId)}`
    ),
  createEngine: (body: {
    scope_id: string;
    name: string;
    description?: string;
    icon?: string;
    config?: Record<string, unknown>;
    status?: string;
  }) =>
    request<EngineCatalogItem>('api/v1/engines', {
      method: 'POST',
      body: JSON.stringify(body)
    }),
  updateEngine: (
    id: string,
    body: {
      name?: string;
      description?: string;
      icon?: string;
      config?: Record<string, unknown>;
      status?: string;
    }
  ) =>
    request<EngineCatalogItem>(`api/v1/engines/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(body)
    }),
  engineCapabilityTerms: () =>
    request<ListResult<string>>('api/v1/engine-capability-terms'),
  createEngineCapabilityTerm: (term: string) =>
    request<{ term: string }>('api/v1/engine-capability-terms', {
      method: 'POST',
      body: JSON.stringify({ term })
    }),
  engineBindings: (scopeId: string) =>
    requestItems<{ scope_id: string; engine_id: string; tag: string }>(
      `api/v1/scopes/${encodeURIComponent(scopeId)}/engine-bindings`
    ),
  setEngineBinding: (scopeId: string, tag: string, engineId: string) =>
    request<{ scope_id: string; engine_id: string; tag: string }>(
      `api/v1/scopes/${encodeURIComponent(scopeId)}/engine-bindings/${encodeURIComponent(tag)}`,
      { method: 'PUT', body: JSON.stringify({ engine_id: engineId }) }
    ),
  removeEngineBinding: (scopeId: string, tag: string, engineId: string) =>
    request<void>(
      `api/v1/scopes/${encodeURIComponent(scopeId)}/engine-bindings/${encodeURIComponent(tag)}/${encodeURIComponent(engineId)}`,
      { method: 'DELETE' }
    ),
  diagnosisOptions: (scopeId: string) =>
    request<{
      skills: DiagnosisCapabilityOption[];
      experts: DiagnosisCapabilityOption[];
      expert_groups: DiagnosisCapabilityOption[];
    }>(`api/v1/diagnosis-options?scope_id=${encodeURIComponent(scopeId)}`),
  skillOptions: (scopeId: string): Promise<SkillCatalogItem[]> =>
    fetchAllPages((page, size) => api.skills(scopeId, '', [], page, size)),
  expertOptions: (scopeId: string): Promise<ExpertCatalogItem[]> =>
    fetchAllPages((page, size) => api.experts(scopeId, '', page, size)),
  skills: (
    scopeId: string,
    query = '',
    tags: string[] = [],
    page?: number,
    pageSize?: number
  ) => {
    const params = new URLSearchParams({ scope_id: scopeId });
    if (page !== undefined && pageSize !== undefined) {
      params.set('page', String(page));
      params.set('page_size', String(pageSize));
    }
    if (query.trim()) params.set('q', query.trim());
    for (const tag of tags) params.append('tag', tag);
    return request<ListResult<SkillCatalogItem>>(
      `api/v1/skills?${params.toString()}`
    );
  },
  experts: (scopeId: string, query = '', page?: number, pageSize?: number) => {
    const params = new URLSearchParams({ scope_id: scopeId });
    if (page !== undefined && pageSize !== undefined) {
      params.set('page', String(page));
      params.set('page_size', String(pageSize));
    }
    if (query.trim()) params.set('q', query.trim());
    return request<ListResult<ExpertCatalogItem>>(
      `api/v1/experts?${params.toString()}`
    );
  },
  createExpert: (body: {
    scope_id: string;
    id: string;
    name: string;
    description?: string;
    tags?: string[];
    config: Record<string, unknown>;
    status?: string;
  }) => request<ExpertCatalogItem>('api/v1/experts', json(body)),
  updateExpert: (
    expertId: string,
    body: { description?: string; tags?: string[]; status?: string }
  ) =>
    request<ExpertCatalogItem>(
      `api/v1/experts/${encodeURIComponent(expertId)}`,
      {
        ...json(body),
        method: 'PATCH'
      }
    ),
  expertVersions: (expertId: string) =>
    requestItems<ExpertVersion>(`api/v1/experts/${expertId}/versions`),
  createExpertVersion: (expertId: string, config: Record<string, unknown>) =>
    request<ExpertVersion>(
      `api/v1/experts/${expertId}/versions`,
      json({ config })
    ),
  publishExpertVersion: (expertId: string, versionId: string) =>
    request<ExpertVersion>(
      `api/v1/experts/${expertId}/versions/${versionId}/publish`,
      { method: 'POST' }
    ),
  expertGroupOptions: (scopeId: string): Promise<ExpertGroupCatalogItem[]> =>
    fetchAllPages(
      (page, size) => api.expertGroups(scopeId, '', page, size),
      200
    ),
  expertGroups: (
    scopeId: string,
    query = '',
    page?: number,
    pageSize?: number
  ) => {
    const params = new URLSearchParams({ scope_id: scopeId });
    if (page !== undefined && pageSize !== undefined) {
      params.set('page', String(page));
      params.set('page_size', String(pageSize));
    }
    if (query.trim()) params.set('q', query.trim());
    return request<ListResult<ExpertGroupCatalogItem>>(
      `api/v1/expert-groups?${params.toString()}`
    );
  },
  createExpertGroup: (body: {
    scope_id: string;
    id: string;
    name: string;
    description?: string;
    tags?: string[];
    config: Record<string, unknown>;
    status?: string;
  }) => request<ExpertGroupCatalogItem>('api/v1/expert-groups', json(body)),
  updateExpertGroup: (
    groupId: string,
    body: { description?: string; tags?: string[]; status?: string }
  ) =>
    request<ExpertGroupCatalogItem>(
      `api/v1/expert-groups/${encodeURIComponent(groupId)}`,
      { ...json(body), method: 'PATCH' }
    ),
  expertGroupVersions: (groupId: string) =>
    requestItems<ExpertGroupVersion>(
      `api/v1/expert-groups/${encodeURIComponent(groupId)}/versions`
    ),
  createExpertGroupVersion: (
    groupId: string,
    config: Record<string, unknown>,
    members: ExpertGroupMember[]
  ) =>
    request<ExpertGroupVersion>(
      `api/v1/expert-groups/${encodeURIComponent(groupId)}/versions`,
      json({ config, members })
    ),
  publishExpertGroupVersion: (groupId: string, versionId: string) =>
    request<ExpertGroupVersion>(
      `api/v1/expert-groups/${encodeURIComponent(groupId)}/versions/${encodeURIComponent(versionId)}/publish`,
      { method: 'POST' }
    ),
  diagnosisSessions: (scopeId: string) =>
    requestItems<DiagnosisSession>(
      `api/v1/diagnosis-sessions?scope_id=${encodeURIComponent(scopeId)}&limit=50`
    ),
  diagnosisEvidence: (sessionID: string, id: string) =>
    request<DiagnosisEvidence>(
      `api/v1/diagnosis-sessions/${sessionID}/evidence/${id}`
    ),
  diagnosisEvidenceHistory: (sessionID: string, cursor: string) => {
    const params = new URLSearchParams({ limit: '50', cursor });
    return request<ListResult<DiagnosisEvidence>>(
      `api/v1/diagnosis-sessions/${encodeURIComponent(sessionID)}/evidence?${params}`
    );
  },
  diagnosisSession: (id: string, before?: number) =>
    request<DiagnosisSnapshot>(
      `api/v1/diagnosis-sessions/${id}/${before ? '?before_sequence=' + before : ''}`
    ),
  forkDiagnosis: (sessionID: string, answerID: string) =>
    request<DiagnosisSession>(
      `api/v1/diagnosis-sessions/${encodeURIComponent(sessionID)}/messages/${encodeURIComponent(answerID)}/fork`,
      json({})
    ),
  startDiagnosis: (body: {
    scope_id: string;
    application_ids?: string[];
    title?: string;
    question: string;
    target_resource_ids: string[];
    provider_id?: string;
    model_name?: string;
    skill_id?: string;
    expert_id?: string;
    expert_group_id?: string;
    links?: string[];
    attachments?: DiagnosisAttachment[];
    scope_shared?: boolean;
    collaboration?: number;
  }) => request<DiagnosisSession>('api/v1/diagnosis-sessions', json(body)),
  setDiagnosisCollaboration: (sessionId: string, collaboration: number) =>
    request<DiagnosisSession>(
      `api/v1/diagnosis-sessions/${sessionId}/collaboration`,
      patch({ collaboration })
    ),
  setDiagnosisSharing: (sessionId: string, scopeShared: boolean) =>
    request<DiagnosisSession>(
      `api/v1/diagnosis-sessions/${sessionId}/sharing`,
      patch({ scope_shared: scopeShared })
    ),
  addDiagnosisTarget: (sessionId: string, resourceId: string) =>
    request<DiagnosisTarget>(
      `api/v1/diagnosis-sessions/${sessionId}/targets`,
      json({ resource_id: resourceId })
    ),
  removeDiagnosisTarget: (sessionId: string, resourceId: string) =>
    request<void>(
      `api/v1/diagnosis-sessions/${sessionId}/targets/${encodeURIComponent(resourceId)}`,
      { method: 'DELETE' }
    ),
  replaceDiagnosisTargets: (
    sessionId: string,
    resourceIds: string[],
    applicationIds: string[]
  ) =>
    request<DiagnosisTarget[]>(
      `api/v1/diagnosis-sessions/${sessionId}/targets`,
      {
        method: 'PUT',
        body: JSON.stringify({
          resource_ids: resourceIds,
          application_ids: applicationIds
        }),
        headers: { 'Content-Type': 'application/json' }
      }
    ),
  setDiagnosisModel: (id: string, provider_id: string, model_name: string) =>
    request<DiagnosisSession>(
      `api/v1/diagnosis-sessions/${id}/model`,
      patch({ provider_id, model_name })
    ),
  askDiagnosis: (
    sessionId: string,
    body: DiagnosisMessageInput & { replace_message_id?: string }
  ) =>
    request<DiagnosisMessage>(
      `api/v1/diagnosis-sessions/${sessionId}/messages`,
      json(body)
    ),
  updateDiagnosisQueuedMessage: (
    sessionId: string,
    messageId: string,
    body: DiagnosisMessageInput
  ) =>
    request<DiagnosisMessage>(
      `api/v1/diagnosis-sessions/${sessionId}/messages/${encodeURIComponent(messageId)}`,
      patch(body)
    ),
  deleteDiagnosisQueuedMessage: (sessionId: string, messageId: string) =>
    request<void>(
      `api/v1/diagnosis-sessions/${sessionId}/messages/${encodeURIComponent(messageId)}`,
      { method: 'DELETE' }
    ),
  guideDiagnosisQueuedMessage: (sessionId: string, messageId: string) =>
    request<void>(
      `api/v1/diagnosis-sessions/${sessionId}/messages/${encodeURIComponent(messageId)}/guide`,
      { method: 'POST' }
    ),
  reorderDiagnosisQueuedMessages: (sessionId: string, messageIds: string[]) =>
    request<void>(`api/v1/diagnosis-sessions/${sessionId}/messages/order`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ message_ids: messageIds })
    }),
  cancelDiagnosis: (sessionId: string) =>
    request<void>(`api/v1/diagnosis-sessions/${sessionId}/cancel`, {
      method: 'POST'
    }),
  deleteDiagnosis: (sessionId: string) =>
    request<void>(`api/v1/diagnosis-sessions/${sessionId}/`, {
      method: 'DELETE'
    }),
  diagnosisEventsURL: (sessionId: string, after = 0) => {
    const params = new URLSearchParams({ after: String(after) });
    return appURL(
      `api/v1/diagnosis-sessions/${sessionId}/events?${params.toString()}`
    );
  },
  inspectionTaskOptions: (scopeId: string): Promise<InspectionTask[]> =>
    fetchAllPages(
      (page, size) => api.inspectionTasks(scopeId, '', page, size),
      200
    ),
  inspectionTasks: (
    scopeId: string,
    query = '',
    page?: number,
    pageSize?: number,
    fields: Record<string, string> = {}
  ) => {
    const params = new URLSearchParams({ scope_id: scopeId });
    if (page !== undefined && pageSize !== undefined) {
      params.set('page', String(page));
      params.set('page_size', String(pageSize));
    }
    if (query.trim()) params.set('q', query.trim());
    for (const key of ['name', 'status', 'schedule', 'target', 'task_id']) {
      if (fields[key]?.trim()) params.set(key, fields[key].trim());
    }
    return request<ListResult<InspectionTask>>(
      `api/v1/inspection-tasks?${params.toString()}`
    );
  },
  deleteInspectionTask: (id: string, scopeId: string) =>
    request<void>(
      `api/v1/inspection-tasks/${id}?scope_id=${encodeURIComponent(scopeId)}`,
      { method: 'DELETE' }
    ),
  inspectionApplications: (scopeId: string) =>
    requestItems<Application>(
      `api/v1/inspection-applications?scope_id=${encodeURIComponent(scopeId)}`
    ),
  inspectionRuns: (
    scopeId: string,
    {
      cursor,
      limit = 50,
      taskId,
      summary = false,
      runIds = [],
      signal
    }: {
      cursor?: string;
      limit?: number;
      taskId?: string;
      summary?: boolean;
      runIds?: string[];
      signal?: AbortSignal;
    } = {}
  ) => {
    const params = new URLSearchParams({
      scope_id: scopeId,
      limit: String(limit)
    });
    if (summary) params.set('view', 'summary');
    if (taskId) params.set('task_id', taskId);
    for (const id of runIds) params.append('run_id', id);
    if (cursor) params.set('cursor', cursor);
    return request<ListResult<InspectionRun>>(
      `api/v1/inspection-runs?${params}`,
      { signal }
    );
  },
  executionEvidencePage: (
    executionId: string,
    cursor?: string,
    signal?: AbortSignal
  ) => {
    const params = new URLSearchParams({ limit: '100' });
    if (cursor) params.set('cursor', cursor);
    return request<ListResult<ExecutionEvidence>>(
      `api/v1/ai-executions/${encodeURIComponent(executionId)}/evidence?${params}`,
      { signal }
    );
  },
  executionEvidence: (executionId: string, evidenceId: string) =>
    requestItems<ExecutionEvidence>(
      `api/v1/ai-executions/${encodeURIComponent(executionId)}/evidence?id=${encodeURIComponent(evidenceId)}`
    ),
  inspectionSummary: (
    scopeId: string,
    taskIds: string[] = [],
    signal?: AbortSignal
  ) => {
    const params = new URLSearchParams({ scope_id: scopeId });
    for (const id of taskIds) params.append('task_id', id);
    return request<InspectionSummary>(`api/v1/inspection-summary?${params}`, {
      signal
    });
  },
  inspectionEvents: (
    scopeId: string,
    {
      q,
      content,
      task,
      taskId,
      eventId,
      from,
      to,
      recentSeconds,
      levels = [],
      cursor,
      limit = 50
    }: {
      q?: string;
      content?: string;
      task?: string;
      taskId?: string;
      eventId?: string;
      from?: string;
      to?: string;
      recentSeconds?: number;
      levels?: string[];
      cursor?: string;
      limit?: number;
    } = {}
  ) => {
    const params = new URLSearchParams({
      scope_id: scopeId,
      limit: String(limit)
    });
    for (const [key, value] of Object.entries({
      q,
      content,
      task,
      task_id: taskId,
      event_id: eventId,
      from,
      to
    }))
      if (value?.trim()) params.set(key, value.trim());
    if (recentSeconds) params.set('recent_seconds', String(recentSeconds));
    for (const level of levels) params.append('level', level);
    if (cursor) params.set('cursor', cursor);
    return request<ListResult<InspectionEvent>>(
      `api/v1/inspection-events?${params}`
    );
  },
  observabilityExecutions: (
    scopeId: string,
    options: ExecutionFilters = {},
    signal?: AbortSignal
  ) =>
    request<ObservabilityExecutionPage>(
      `api/v1/observability/executions?${executionSearchParams(scopeId, options)}`,
      { signal }
    ),
  observabilityExecution: (
    scopeId: string,
    kind: string,
    id: string,
    signal?: AbortSignal
  ) =>
    request<ObservabilityDetail>(
      `api/v1/observability/executions/${encodeURIComponent(kind)}/${encodeURIComponent(id)}?scope_id=${encodeURIComponent(scopeId)}`,
      { signal }
    ),
  observabilityExecutionsStream: (
    scopeId: string,
    options: ExecutionFilters = {}
  ) =>
    appURL(
      `api/v1/observability/executions/stream?${executionSearchParams(scopeId, options)}`
    ).toString(),
  observabilityExecutionStream: (scopeId: string, kind: string, id: string) =>
    appURL(
      `api/v1/observability/executions/${encodeURIComponent(kind)}/${encodeURIComponent(id)}/stream?scope_id=${encodeURIComponent(scopeId)}`
    ).toString(),
  startInspectionRun: (taskId: string, scopeId: string) =>
    request<{ run_id: string }>(
      `api/v1/inspection-tasks/${taskId}/runs?scope_id=${encodeURIComponent(scopeId)}`,
      { method: 'POST' }
    ),
  setInspectionTaskStatus: (taskId: string, scopeId: string, status: string) =>
    request<void>(
      `api/v1/inspection-tasks/${taskId}/status`,
      patch({ scope_id: scopeId, status })
    ),
  notificationSummary: (scopeId: string, signal?: AbortSignal) =>
    request<NotificationSummary>(
      `api/v1/notification-summary?scope_id=${encodeURIComponent(scopeId)}`,
      { signal }
    ),
  notificationAccess: () =>
    request<NotificationAccess>('api/v1/notification-access'),
  redispatchNotification: (id: string, scopeId: string) =>
    request<{ status: 'queued' }>(
      `api/v1/inspection-events/${encodeURIComponent(id)}/redispatch`,
      json({ scope_id: scopeId })
    ),
  retryNotification: (id: string, scopeId: string, attempt: number) =>
    request<{ status: 'queued' }>(
      `api/v1/notification-deliveries/${encodeURIComponent(id)}/retry`,
      json({ scope_id: scopeId, attempt })
    ),
  notificationChannels: (scopeId: string) =>
    requestItems<NotificationChannel>(
      `api/v1/notification-channels?scope_id=${encodeURIComponent(scopeId)}`
    ),
  notificationProviders: (scopeId: string) =>
    requestItems<NotificationProvider>(
      `api/v1/notification-providers?scope_id=${encodeURIComponent(scopeId)}`
    ),
  createConfiguredNotificationChannel: (body: Record<string, unknown>) =>
    request<NotificationChannel>('api/v1/notification-channels', json(body)),
  updateConfiguredNotificationChannel: (
    id: string,
    body: Pick<NotificationChannel, 'scope_id' | 'revision'> &
      Partial<
        Pick<
          NotificationChannel,
          'name' | 'labels' | 'status' | 'rate_limit_per_minute' | 'config'
        >
      > & { clear_tls?: boolean }
  ) =>
    request<NotificationChannel>(
      `api/v1/notification-channels/${encodeURIComponent(id)}`,
      patch(body)
    ),
  deleteConfiguredNotificationChannel: (id: string, scopeId: string) =>
    request<void>(
      `api/v1/notification-channels/${encodeURIComponent(id)}?scope_id=${encodeURIComponent(scopeId)}`,
      { method: 'DELETE' }
    ),
  testNotificationChannelDraft: (
    scopeId: string,
    kind: string,
    config: Record<string, string>,
    existing?: { channel_id: string; revision: number; clear_tls: boolean }
  ) =>
    request<{ status: 'sent' }>(
      'api/v1/notification-channels/test',
      json({ scope_id: scopeId, kind, config, ...existing })
    ),
  testConfiguredNotificationChannel: (id: string, scopeId: string) =>
    request<{ status: string }>(
      `api/v1/notification-channels/${encodeURIComponent(id)}/test?scope_id=${encodeURIComponent(scopeId)}`,
      { method: 'POST' }
    ),
  inspectionNotificationRules: (
    scopeId: string,
    query = '',
    page?: number,
    pageSize?: number
  ) => {
    const params = new URLSearchParams({ scope_id: scopeId });
    if (page !== undefined && pageSize !== undefined) {
      params.set('page', String(page));
      params.set('page_size', String(pageSize));
    }
    if (query.trim()) params.set('q', query.trim());
    return request<ListResult<InspectionNotificationRule>>(
      `api/v1/inspection-notification-rules?${params.toString()}`
    );
  },
  inspectionNotificationRecords: (
    ruleId: string,
    scopeId: string,
    cursor?: string,
    limit = 50
  ) => {
    const params = new URLSearchParams({
      scope_id: scopeId,
      limit: String(limit)
    });
    if (cursor) params.set('cursor', cursor);
    return request<ListResult<NotificationRecord>>(
      `api/v1/inspection-notification-rules/${encodeURIComponent(ruleId)}/notifications?${params}`
    );
  },
  inspectionEventNotifications: (
    eventId: string,
    scopeId: string,
    page = 1,
    pageSize = 50,
    signal?: AbortSignal
  ) =>
    request<EventNotifications>(
      `api/v1/inspection-events/${encodeURIComponent(eventId)}/notifications?scope_id=${encodeURIComponent(scopeId)}&page=${page}&page_size=${pageSize}`,
      { signal }
    ),
  createInspectionNotificationRule: (body: Record<string, unknown>) =>
    request<InspectionNotificationRule>(
      'api/v1/inspection-notification-rules',
      json(body)
    ),
  updateInspectionNotificationRule: (
    id: string,
    body: Record<string, unknown>
  ) =>
    request<InspectionNotificationRule>(
      `api/v1/inspection-notification-rules/${encodeURIComponent(id)}`,
      patch(body)
    ),
  deleteInspectionNotificationRule: (id: string, scopeId: string) =>
    request<void>(
      `api/v1/inspection-notification-rules/${encodeURIComponent(id)}?scope_id=${encodeURIComponent(scopeId)}`,
      { method: 'DELETE' }
    ),
  createInspectionTask: (body: Record<string, unknown>) =>
    request<InspectionTask>('api/v1/inspection-tasks', json(body)),
  updateInspectionTask: (id: string, body: Record<string, unknown>) =>
    request<InspectionTask>(
      `api/v1/inspection-tasks/${encodeURIComponent(id)}`,
      patch(body)
    ),
  previewInspectionSchedule: (cron: string, signal: AbortSignal) =>
    request<{ times: string[] }>('api/v1/inspection-tasks/schedule-preview', {
      ...json({ cron }),
      signal
    }),
  debugInspectionTask: (body: Record<string, unknown>) =>
    request<{ run_id: string }>('api/v1/inspection-tasks/debug', json(body)),
  inspectionDebugProgress: (
    scopeId: string,
    runId: string,
    signal: AbortSignal,
    cursor = ''
  ) =>
    request<InspectionDebugProgress>(
      `api/v1/inspection-runs/${encodeURIComponent(runId)}/debug?scope_id=${encodeURIComponent(scopeId)}&cursor=${encodeURIComponent(cursor)}`,
      { signal }
    ),
  discoverMCP: (resourceId: string) =>
    request<MCPSnapshot>(`api/v1/mcp-servers/${resourceId}/discover`, {
      method: 'POST'
    }),
  testDraftAgentResourceHealth: (body: {
    kind: string;
    mcp_resource_id: string;
    resource_id?: string;
    config?: Record<string, unknown>;
    credential?: Record<string, unknown>;
  }) =>
    request<{ status: string; message: string; latency_ms: number }>(
      'api/v1/mcp-servers/agent-health-tests',
      json(body)
    ),
  mcpSnapshots: (resourceId: string, signal?: AbortSignal) =>
    requestItems<MCPSnapshot>(
      `api/v1/mcp-servers/${resourceId}/snapshots?limit=20`,
      { signal }
    ),
  testDraftMCP: (body: {
    transport: string;
    url: string;
    token?: string;
    request_headers?: Record<string, string>;
    tool_allowlist?: string[];
    timeout_seconds?: number;
    max_response_bytes?: number;
    tls_ca?: string;
    tls_cert?: string;
    tls_key?: string;
    tls_skip_verify?: boolean;
  }) => request<MCPSnapshot>('api/v1/mcp-servers/test-draft', json(body)),
  relations: (id: string, signal?: AbortSignal) =>
    requestItems<Relation>(`api/v1/resources/${id}/relations`, { signal }),
  createRelation: (id: string, body: Record<string, unknown>) =>
    request<Relation>(`api/v1/resources/${id}/relations`, json(body)),
  updateRelation: (
    resourceId: string,
    relationId: string,
    relation_type: string,
    direction: DependencyDirection
  ) =>
    request<void>(
      `api/v1/resources/${resourceId}/relations/${relationId}`,
      patch({ relation_type, direction })
    ),
  deleteRelation: (resourceId: string, relationId: string) =>
    request<void>(`api/v1/resources/${resourceId}/relations/${relationId}`, {
      method: 'DELETE'
    }),
  topology: (id: string, signal?: AbortSignal) =>
    request<ListResult<TopologyNode>>(
      `api/v1/resources/${id}/topology?depth=4&max_nodes=40`,
      { signal }
    ),
  users: (page = 1, pageSize = 50, query = '') => {
    const params = new URLSearchParams({
      page: String(page),
      page_size: String(pageSize)
    });
    if (query.trim()) params.set('q', query.trim());
    return request<ListResult<User>>(`api/v1/users/?${params}`);
  },
  userOptions: (): Promise<User[]> =>
    fetchAllPages((page, size) => api.users(page, size), 200),
  createUser: (body: {
    id: string;
    email: string;
    phone: string;
    name: string;
    password: string;
    password_mode: 'manual' | 'generated';
    grants: Array<{
      scope_id: string;
      role_id: string;
      resource_grants: Array<{
        resource_id: string;
        role_id: string;
      }>;
    }>;
  }) => request<CreateUserResult>('api/v1/users/', json(body)),
  resetUserPassword: (id: string) =>
    request<{ one_time_password: string }>(
      `api/v1/users/${id}/password-reset`,
      {
        method: 'POST'
      }
    ),
  updateUser: (
    id: string,
    body: {
      status?: string;
      name?: string;
      email?: string;
      phone?: string;
    }
  ) => request<User>(`api/v1/users/${id}`, patch(body)),
  groups: () => requestItems<Group>('api/v1/groups/'),
  roles: () => requestItems<RoleDefinition>('api/v1/roles/'),
  bindings: () => requestItems<RoleBinding>('api/v1/role-bindings/'),
  createBinding: (body: Record<string, unknown>) =>
    request<RoleBinding>('api/v1/role-bindings/', json(body)),
  deleteBinding: (id: string) =>
    request<void>(`api/v1/role-bindings/${id}`, { method: 'DELETE' }),
  resourceRoles: () =>
    requestItems<ResourceRoleDefinition>('api/v1/resource-roles/'),
  resourceBindings: () =>
    requestItems<ResourceRoleBinding>('api/v1/resource-role-bindings/'),
  auditLogs: (cursor?: string, limit = 100) => {
    const params = new URLSearchParams({ limit: String(limit) });
    if (cursor) params.set('cursor', cursor);
    return request<ListResult<AuditEvent>>(`api/v1/audit-logs?${params}`);
  },
  createResourceBinding: (body: Record<string, unknown>) =>
    request<ResourceRoleBinding>('api/v1/resource-role-bindings/', json(body)),
  deleteResourceBinding: (id: string) =>
    request<void>(`api/v1/resource-role-bindings/${id}`, {
      method: 'DELETE'
    })
};
