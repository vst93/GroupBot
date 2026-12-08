export type AgentTool = {
  id: string;
  name: string;
  description: string;
  available: boolean;
  reason?: string;
  model_source?: string;
};
export type NativeModel = {
  id: string;
  name: string;
  provider: string;
};
export type NativeModelCatalog = {
  items: NativeModel[];
  default_model?: string;
  source: string;
};
export type ServiceStatus = {
  version: string;
  runtimes: string[];
  tools?: AgentTool[];
  event_transport: string;
  native_development?: boolean;
  native_chat_ready?: boolean;
  native_chat_unavailable_reason?: string;
  native_execution_blocked?: boolean;
};
export type NativeProfile = {
  id: string;
  generation: number;
  name: string;
  binary_path: string;
  cwd: string;
  agent_dir: string;
  trust_mode: "personal_trusted_local";
  max_run_seconds: number;
  inherit_extensions: boolean;
  deny_child_processes: boolean;
  // Absolute --skill paths registered by the Owner; references only.
  skills_dirs: string[];
};
export type NativeBinding = {
  agent_id: string;
  generation: number;
  profile_id: string;
  profile_generation: number;
};
export type NativeSession = NativeBinding & {
  session_id: string;
  conversation_id: string;
  reference: string;
  native_id: string;
  state: "new" | "ready" | "busy" | "degraded" | "quarantined" | "retired";
  error_code: string;
};
export type NativeHistoryItem = {
  cursor: number;
  type: string;
  occurred_at: string;
  run_id?: string;
  status?: string;
  error_code?: string;
};
export type NativeHistoryPage = {
  items: NativeHistoryItem[];
  next_cursor: number;
  has_more: boolean;
};
export type NativeMessageDelivery = {
  session_id: string;
  event_id: string;
  conversation_sequence: number;
  agent_id: string;
  source_agent_id: string;
  source_run_id: string;
  root_message_id: string;
  revision: number;
  priority: number;
  state: "pending" | "submitted" | "accepted" | "settled" | "unknown" | "";
  exclusion: "" | "native_self_origin" | "not_selected";
  run_id: string;
  execution_fence: number;
  attempt: number;
};
export type NativeDeliveryPage = {
  items: NativeMessageDelivery[];
  next_cursor: number;
  has_more: boolean;
};
export type NativeCollaborationAudit = {
  cursor: number;
  run_id: string;
  operation_id: string;
  agent_id: string;
  operation: string;
  outcome: "succeeded" | "refused";
  occurred_at: string;
};
export type NativeCollaborationAuditPage = {
  items: NativeCollaborationAudit[];
  next_cursor: number;
  has_more: boolean;
};
export type Agent = {
  id: string;
  name: string;
  instructions: string;
  personality: string;
  runtime: string;
  model_id: string;
};
export type GroupCheckpoint = {
  id: string;
  group_id: string;
  revision: number;
  status: "candidate" | "current" | "rejected" | "archived";
  objective: string;
  constraints: string[];
  artifact_refs: string[];
  open_questions: string[];
  source_run_id: string;
  author_agent_id: string;
  created_at: string;
  updated_at: string;
};
export type GroupBlackboardEntry = {
  id: string;
  group_id: string;
  key: string;
  value: string;
  revision: number;
  status: "active" | "archived";
  source_run_id: string;
  author_agent_id: string;
  created_at: string;
  updated_at: string;
};
export type MemoryBatchDecision = {
  memory_id: string;
  expected_revision: number;
  decision: "activate" | "archive" | "promote";
};
export type MemoryBatchResult = { batch_id: string; items: Memory[] };
export type ReflectionControl = {
  group_id: string;
  enabled: boolean;
  daily_run_limit: number;
  revision: number;
  updated_at: string;
};
export type ReflectionRequest = {
  id: string;
  owner_id: string;
  group_id: string;
  goal_id: string;
  source_run_id: string;
  dispatch_run_id: string;
  trigger: string;
  dedupe_key: string;
  status: string;
  attempt: number;
  lease_owner: string;
  lease_until: string;
  result: string;
  error_code: string;
  created_at: string;
  updated_at: string;
};
export type StrategyProposal = {
  id: string;
  owner_id: string;
  group_id: string;
  reflection_id: string;
  title: string;
  proposal: string;
  status: "candidate" | "approved" | "rejected" | "archived";
  revision: number;
  reviewed_at: string;
  created_at: string;
  updated_at: string;
};
export type GroupCharter = {
  group_id: string;
  owner_id: string;
  revision: number;
  decision_rules: string[];
  quality_requirements: string[];
  budget_policy: string;
  boundaries: string[];
  updated_by: string;
  created_at: string;
  updated_at: string;
};
export type GroupProposal = {
  id: string;
  owner_id: string;
  group_id: string;
  title: string;
  body: string;
  status: "draft" | "open" | "accepted" | "rejected" | "expired";
  revision: number;
  decision: string;
  decision_basis: string;
  source_run_id: string;
  author_agent_id: string;
  expires_at: string;
  created_at: string;
  updated_at: string;
};
export type GroupCapability = {
  id: string;
  owner_id: string;
  group_id: string;
  tag: string;
  description: string;
  constraints: string;
  status: "active" | "revoked";
  revision: number;
  created_at: string;
  updated_at: string;
};
export type CrossGroupRequest = {
  id: string;
  owner_id: string;
  requester_group_id: string;
  provider_group_id: string;
  capability_id: string;
  title: string;
  request_text: string;
  status: "proposed" | "accepted" | "rejected" | "completed" | "cancelled";
  revision: number;
  source_run_id: string;
  created_at: string;
  updated_at: string;
};
export type CrossGroupExchange = {
  id: string;
  owner_id: string;
  request_id: string;
  source_group_id: string;
  target_group_id: string;
  artifact_id: string;
  status: "offered" | "accepted" | "rejected" | "revoked";
  revision: number;
  created_at: string;
  updated_at: string;
};
export type GroupStrategyPolicy = {
  group_id: string;
  owner_id: string;
  proposal_id: string;
  policy_text: string;
  revision: number;
  updated_at: string;
};
export type P2StrategyHistory = {
  id: string;
  owner_id: string;
  group_id: string;
  proposal_id: string;
  operation: "apply" | "rollback";
  before_text: string;
  after_text: string;
  revision: number;
  created_at: string;
};
export type FeishuBinding = {
  id: string;
  owner_id: string;
  group_id: string;
  chat_id: string;
  status: "active" | "revoked";
  revision: number;
  created_at: string;
  updated_at: string;
};
export type Group = {
  id: string;
  name: string;
  leader_id: string;
  main_conversation_id: string;
  native?: boolean;
};
export type Conversation = {
  id: string;
  agent_id: string;
  group_id: string;
  parent_id: string;
  session_ids?: string[];
  title: string;
  created_at: string;
};
export type UsageBucket = {
  key: string;
  label: string;
  runs: number;
  input_tokens: number | null;
  output_tokens: number | null;
  cached_input_tokens: number | null;
  cost_usd: number | null;
  unknown_runs: number;
};
export type UsageReport = {
  days: number;
  since: string;
  total: UsageBucket;
  by_day: UsageBucket[];
  by_agent: UsageBucket[];
  by_model: UsageBucket[];
  native_runs: number;
  unknown_runs: number;
};
export type ContextRef = {
  conversation_id: string;
  message_id: string;
  conversation_title?: string;
};
export type MessageQuote = {
  id: string;
  content: string;
  role: string;
  author_agent_id: string;
};
export type ConversationUnread = {
  conversation_id: string;
  last_read_seq: number;
  unread: number;
  latest_seq: number;
};
export type APIToken = {
  id: string;
  name: string;
  scopes: string[];
  conversation_id: string;
  expires_at?: string;
  last_used_at?: string;
  revoked_at?: string;
  created_at: string;
  revision: number;
};
export type IMBinding = {
  id: string;
  platform: string;
  group_id: string;
  chat_id: string;
  status: "active" | "revoked";
  revision: number;
  created_at: string;
  updated_at: string;
};
export type MCPServer = {
  id: string;
  name: string;
  transport: "http" | "stdio";
  target: string;
  args: string[];
  headers: Record<string, string>;
  description: string;
  enabled: boolean;
  revision: number;
  created_at: string;
  updated_at: string;
};
export type Attachment = {
  id: string;
  message_id: string;
  conversation_id: string;
  filename: string;
  media_type: string;
  size_bytes: number;
  sha256: string;
  text_extracted: boolean;
  created_at: string;
};
export type MessageSearchHit = Message & {
  conversation_title: string;
  group_id: string;
  group_name: string;
};
export type Message = {
  id: string;
  conversation_id: string;
  seq: number;
  role: string;
  content: string;
  author_agent_id: string;
  created_at: string;
  reply_to_id?: string;
  context_refs?: ContextRef[];
};
export type Run = {
  id: string;
  conversation_id: string;
  agent_id: string;
  status: string;
  error_code?: string | null;
};
export type Event = {
  cursor: number;
  conversation_id: string;
  type: string;
  data: unknown;
  occurred_at: string;
};
export type Model = {
  id: string;
  runtime: string;
  provider: string;
  name: string;
  model: string;
  configured: boolean;
  api: string;
};
export type Mission = {
  id: string;
  group_id: string;
  title: string;
  description: string;
  status: string;
  revision: number;
  created_at: string;
  updated_at: string;
};
export type Goal = {
  id: string;
  group_id: string;
  mission_id: string;
  title: string;
  objective: string;
  acceptance_criteria: string[];
  status: string;
  revision: number;
  created_at: string;
  updated_at: string;
};
export type GoalBudget = {
  goal_id: string;
  daily_run_limit: number | null;
  daily_cost_limit_usd: number | null;
  runs_used_today: number;
  runs_reserved: number;
  cost_used_today_usd: number | null;
  cost_usage_unknown: boolean;
  revision: number;
  updated_at: string;
};
export type GoalLoopControl = {
  goal_id: string;
  failure_limit: number;
  base_backoff_seconds: number;
  max_backoff_seconds: number;
  no_progress_seconds: number;
  failure_count: number;
  next_dispatch_at: string;
  last_progress_at: string;
  pause_reason: string;
  revision: number;
  updated_at: string;
};
export type SchedulerJob = {
  id: string;
  group_id: string;
  goal_id: string;
  task_id: string;
  agent_id: string;
  run_id: string;
  event_key: string;
  status: string;
  attempt: number;
  fence: number;
  error_code: string;
  created_at: string;
  updated_at: string;
};
export type Drive = {
  agent_id: string;
  initiative_level: number;
  focus: string;
  enabled: boolean;
  revision: number;
  updated_at: string;
};
export type DriveTaskCandidate = {
  task_id: string;
  title: string;
  conversation_id: string;
  task_updated_at: string;
  goal_revision: number;
  drive_revision: number;
  group_control_revision: number;
};
export type DriveSelection = {
  reason: string;
  candidate: DriveTaskCandidate | null;
};
export type GroupControl = {
  group_id: string;
  execution_state: "running" | "paused" | "stopped";
  revision: number;
  stop_reason: string;
};
export type NativeAutonomyPolicy = {
  group_id: string;
  enabled: boolean;
  revision: number;
  updated_at: string;
};
export type Artifact = {
  id: string;
  group_id: string;
  goal_id: string;
  task_id: string;
  source_run_id: string;
  kind: string;
  title: string;
  summary: string;
  uri: string;
  version: string;
  content_hash: string;
  status: "submitted" | "approved" | "rejected";
  review_note: string;
  revision: number;
};
export type HumanInboxItem = {
  kind: "approval" | "artifact" | "task" | "goal" | "job" | "memory";
  id: string;
  group_id: string;
  group_name: string;
  conversation_id: string;
  title: string;
  status: string;
  occurred_at: string;
  revision?: number;
  fence?: number;
  error_code?: string;
  scope?: string;
  scope_id?: string;
};
export type ApprovalRequest = {
  id: string;
  group_id: string;
  source_run_id: string;
  action: string;
  rationale: string;
  arguments: unknown;
  arguments_hash: string;
  status: "pending" | "approved" | "rejected" | "expired";
  review_note: string;
  revision: number;
};
export type Task = {
  required_check?: "utf8-json-syntax/v1";
  required_test?: "go-test/v1";
  native_agent_id?: string;
  id: string;
  cursor: number;
  group_id: string;
  goal_id: string;
  conversation_id: string;
  title: string;
  work_type: string;
  target: string;
  target_version: string;
  lane: string;
  variant: string;
  status: string;
  claimed_by: string;
  result_note: string;
  workspace_root_id: string;
  resource_path: string;
  created_at: string;
  updated_at: string;
};
export type Workspace = {
  id: string;
  group_id: string;
  name: string;
  root_path: string;
  created_at: string;
};
export type Memory = {
  id: string;
  cursor: number;
  scope_type: string;
  scope_agent_id: string;
  scope_group_id: string;
  scope_session_id: string;
  kind: string;
  content: string;
  revision: number;
  status: string;
  sensitivity: string;
  tags: string[];
  source_refs: string[];
  created_at: string;
  updated_at: string;
};
export type ScheduledTask = {
  id: string;
  name: string;
  scope: "group" | "agent";
  group_id: string;
  agent_id: string;
  goal_id: string;
  task_id: string;
  prompt: string;
  interval_minutes: number;
  enabled: boolean;
  revision: number;
  next_run_at: string;
  last_run_at: string;
  created_by: string;
  created_at: string;
  updated_at: string;
};
export type Member = { agent_id: string; name: string; archived: boolean };
export type Page<T> = { items: T[]; next_cursor?: number };
export type MessageEventData = Message;
export type RunEventData = Run & {
  run_id?: string;
  text?: string;
  error_code?: string;
  tool?: string;
};
export type RuntimeEvent = {
  run_id?: string;
  text?: string;
  status?: string;
  error_code?: string;
  tool?: string;
  conversation_id?: string;
  agent_id?: string;
  role?: string;
  content?: string;
  id?: string;
  seq?: number;
  author_agent_id?: string;
  created_at?: string;
  occurred_at?: string;
};
