export type Agent = {
  id: string;
  name: string;
  runtime: string;
  model_id: string;
};
export type Group = {
  id: string;
  name: string;
  leader_id: string;
  main_conversation_id: string;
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
export type Message = {
  id: string;
  conversation_id: string;
  seq: number;
  role: string;
  content: string;
  author_agent_id: string;
  created_at: string;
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
  provider: string;
  name: string;
  model: string;
  configured: boolean;
  api: string;
};
export type Task = {
  id: string;
  cursor: number;
  group_id: string;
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
export type Member = { agent_id: string; name: string; archived: boolean };
export type Page<T> = { items: T[]; next_cursor?: number };
export type MessageEventData = Message;
export type RunEventData = Run & {
  run_id?: string;
  text?: string;
  error_code?: string;
};
export type RuntimeEvent = {
  run_id?: string;
  text?: string;
  status?: string;
  error_code?: string;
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
