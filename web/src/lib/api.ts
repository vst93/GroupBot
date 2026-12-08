import { tNow } from "./prefs";
import type {
  Agent,
  Attachment,
  ServiceStatus,
  NativeProfile,
  NativeBinding,
  NativeSession,
  NativeHistoryPage,
  NativeDeliveryPage,
  NativeCollaborationAuditPage,
  ApprovalRequest,
  Artifact,
  Conversation,
  Drive,
  DriveSelection,
  DriveTaskCandidate,
  Goal,
  GoalBudget,
  GoalLoopControl,
  GroupCheckpoint,
  GroupBlackboardEntry,
  GroupControl,
  NativeAutonomyPolicy,
  HumanInboxItem,
  SchedulerJob,
  ScheduledTask,
  Event,
  Group,
  Member,
  Memory,
  APIToken,
  ContextRef,
  ConversationUnread,
  IMBinding,
  MessageSearchHit,
  MCPServer,
  UsageReport,
  Mission,
  Message,
  Model,
  AgentTool,
  NativeModelCatalog,
  MemoryBatchDecision,
  MemoryBatchResult,
  ReflectionControl,
  ReflectionRequest,
  StrategyProposal,
  GroupCharter,
  GroupProposal,
  GroupCapability,
  CrossGroupRequest,
  CrossGroupExchange,
  GroupStrategyPolicy,
  P2StrategyHistory,
  FeishuBinding,
  Page,
  Run,
  Task,
  Workspace,
} from "./types";

export type DrivePatch = {
  expected_revision: number;
  initiative_level: number;
  focus: string;
  enabled: boolean;
};

// The exact sentences the service sends for the codes whose wording is fixed. A
// message that differs from this is specific detail and must not be replaced.
const genericServerMessages: Record<string, string> = {
  not_found: "Resource not found",
  conflict: "Operation conflicts with current state or idempotency key",
  group_empty: "Add an active member before sending a group message",
  queue_full: "Pending run limit reached",
  internal_error: "Request could not be completed",
};

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

const tokenStorageKey = "groupbot.owner-token";
let unauthorizedHandler: (() => void) | undefined;
export function setUnauthorizedHandler(handler: () => void) {
  unauthorizedHandler = handler;
}
export function handleUnauthorized() {
  unauthorizedHandler?.();
}
export function getToken() {
  return window.localStorage.getItem(tokenStorageKey) ?? "";
}
export function saveToken(token: string) {
  window.localStorage.setItem(tokenStorageKey, token.trim());
}
export function clearToken() {
  window.localStorage.removeItem(tokenStorageKey);
}
export function hasToken() {
  return Boolean(getToken());
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  const token = getToken();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  if (init.body !== undefined && !headers.has("Content-Type"))
    headers.set("Content-Type", "application/json");
  let response: Response;
  try {
    response = await fetch(path, {
      ...init,
      headers,
      credentials: "same-origin",
    });
  } catch (error) {
    throw new ApiError(
      0,
      "network_error",
      error instanceof Error ? error.message : tNow("api.networkError"),
    );
  }
  if (response.status === 401) {
    unauthorizedHandler?.();
  }
  if (!response.ok) {
    let code = "request_failed";
    let message = tNow("api.requestFailed", { status: response.status });
    try {
      const body = (await response.json()) as {
        error?: { code?: string; message?: string };
      };
      code = body.error?.code ?? code;
      const server = body.error?.message?.trim() ?? "";
      // The service sends a code plus an English sentence. A code can carry more
      // than one meaning — "conflict" covers several distinct refusals — so the
      // client only replaces the *generic* sentence for that code and passes a
      // specific one through. Translating an unknown sentence would lose detail the
      // server deliberately provided.
      const generic = genericServerMessages[code];
      const key = `api.err.${code}`;
      const localised = tNow(key);
      if (server && server !== generic) {
        message = server;
      } else if (localised !== key) {
        message = localised;
      } else if (server) {
        message = server;
      }
    } catch {
      // The response may be an empty 204 or non-JSON proxy error.
    }
    throw new ApiError(response.status, code, message);
  }
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

const list = <T>(path: string) =>
  request<{ items: T[] }>(path).then((value) => value.items ?? []);
export const api = {
  status: () => request<ServiceStatus>("/api/v1/status"),
  usage: (days = 30) => request<UsageReport>(`/api/v1/usage?days=${days}`),
  retryRun: (id: string) =>
    request<Run>(`/api/v1/runs/${encodeURIComponent(id)}/retry`, {
      method: "POST",
    }),
  unread: () =>
    request<{ items: ConversationUnread[]; total: number }>(
      "/api/v1/conversations/unread",
    ),
  markRead: (conversationId: string, throughSeq?: number) =>
    request<ConversationUnread>(
      `/api/v1/conversations/${encodeURIComponent(conversationId)}/read`,
      {
        method: "POST",
        body: JSON.stringify(
          throughSeq === undefined ? {} : { through_seq: throughSeq },
        ),
      },
    ),
  apiTokens: () =>
    request<{ items: APIToken[]; scopes: string[] }>("/api/v1/api-tokens"),
  createAPIToken: (body: {
    name: string;
    scopes: string[];
    conversation_id?: string;
    expires_in_days?: number;
  }) =>
    request<{ token: APIToken; secret: string; notice: string }>(
      "/api/v1/api-tokens",
      { method: "POST", body: JSON.stringify(body) },
    ),
  revokeAPIToken: (id: string, expectedRevision: number) =>
    request<APIToken>(`/api/v1/api-tokens/${encodeURIComponent(id)}/revoke`, {
      method: "POST",
      body: JSON.stringify({ expected_revision: expectedRevision }),
    }),
  imBindings: (groupId: string, platform = "") =>
    list<IMBinding>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/im-bindings${platform ? `?platform=${encodeURIComponent(platform)}` : ""}`,
    ),
  bindIM: (groupId: string, platform: string, chatId: string) =>
    request<IMBinding>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/im-bindings`,
      {
        method: "POST",
        body: JSON.stringify({ platform, chat_id: chatId }),
      },
    ),
  revokeIMBinding: (id: string, expectedRevision: number) =>
    request<IMBinding>(`/api/v1/im-bindings/${encodeURIComponent(id)}/revoke`, {
      method: "POST",
      body: JSON.stringify({ expected_revision: expectedRevision }),
    }),
  mcpServers: () => list<MCPServer>("/api/v1/mcp-servers"),
  createMCPServer: (body: {
    name: string;
    transport: "http" | "stdio";
    target: string;
    args?: string[];
    headers?: Record<string, string>;
    description?: string;
    enabled?: boolean;
  }) =>
    request<MCPServer>("/api/v1/mcp-servers", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateMCPServer: (
    id: string,
    body: {
      expected_revision: number;
      enabled?: boolean;
      description?: string;
      headers?: Record<string, string>;
    },
  ) =>
    request<MCPServer>(`/api/v1/mcp-servers/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  deleteMCPServer: (id: string, expectedRevision: number) =>
    request<void>(`/api/v1/mcp-servers/${encodeURIComponent(id)}`, {
      method: "DELETE",
      body: JSON.stringify({ expected_revision: expectedRevision }),
    }),
  searchMessages: (q: string, limit = 20) =>
    request<{ items: MessageSearchHit[] }>(
      `/api/v1/messages/search?q=${encodeURIComponent(q)}&limit=${limit}`,
    ),
  humanInbox: () => list<HumanInboxItem>("/api/v1/human-inbox"),
  discoverPi: () =>
    request<{ binary_path: string; cwd: string; launcher?: "volta" }>(
      "/api/v1/profiles/discover-pi",
    ),
  discoverPiModels: () =>
    request<NativeModelCatalog>("/api/v1/profiles/discover-pi/models"),
  profiles: () => list<NativeProfile>("/api/v1/profiles"),
  archiveProfile: (id: string) =>
    request<void>(`/api/v1/profiles/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  tools: () => list<AgentTool>("/api/v1/tools"),
  profileModels: (id: string, generation?: number) =>
    request<NativeModelCatalog>(
      `/api/v1/profiles/${encodeURIComponent(id)}/models${generation ? `?generation=${generation}` : ""}`,
    ),
  createProfile: (
    body: Omit<NativeProfile, "id" | "generation"> & {
      trust_acknowledged: boolean;
    },
  ) =>
    request<NativeProfile>("/api/v1/profiles", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  nativeBinding: (id: string) =>
    request<NativeBinding>(
      `/api/v1/agents/${encodeURIComponent(id)}/native-profile`,
    ),
  rebindNative: (
    id: string,
    body: {
      profile_id: string;
      profile_generation: number;
      expected_generation: number;
      new_context_acknowledged: boolean;
    },
  ) =>
    request<NativeBinding>(
      `/api/v1/agents/${encodeURIComponent(id)}/native-profile`,
      { method: "PUT", body: JSON.stringify(body) },
    ),
  nativeSessions: (id: string) =>
    list<NativeSession>(
      `/api/v1/conversations/${encodeURIComponent(id)}/native-sessions`,
    ),
  nativeHistory: (id: string, after = 0, limit = 100) =>
    request<NativeHistoryPage>(
      `/api/v1/conversations/${encodeURIComponent(id)}/native-history?after=${after}&limit=${limit}`,
    ),
  nativeDeliveries: (id: string, after: number, limit = 199) =>
    request<NativeDeliveryPage>(
      `/api/v1/conversations/${encodeURIComponent(id)}/native-deliveries?after=${after}&limit=${limit}`,
    ),
  nativeCollaborationAudit: (id: string, after: number, limit = 50) =>
    request<NativeCollaborationAuditPage>(
      `/api/v1/groups/${encodeURIComponent(id)}/native-collaboration-audit?after=${after}&limit=${limit}`,
    ),
  models: () => list<Model>("/api/v1/models"),
  agents: () => list<Agent>("/api/v1/agents"),
  schedules: (filter: { group?: string; agent?: string } = {}) => {
    const query = new URLSearchParams();
    if (filter.group) query.set("group", filter.group);
    if (filter.agent) query.set("agent", filter.agent);
    const suffix = query.toString();
    return list<ScheduledTask>(
      `/api/v1/schedules${suffix ? `?${suffix}` : ""}`,
    );
  },
  createSchedule: (body: {
    name: string;
    scope?: "group" | "agent";
    group_id?: string;
    agent_id?: string;
    goal_id?: string;
    task_id?: string;
    prompt: string;
    interval_minutes: number;
    enabled?: boolean;
  }) =>
    request<ScheduledTask>("/api/v1/schedules", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateSchedule: (
    id: string,
    body: {
      name?: string;
      prompt?: string;
      interval_minutes?: number;
      enabled?: boolean;
      agent_id?: string;
      expected_revision: number;
    },
  ) =>
    request<ScheduledTask>(`/api/v1/schedules/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  deleteSchedule: (id: string) =>
    request<void>(`/api/v1/schedules/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  agentToolPolicy: (id: string) =>
    request<{
      agent_allow_tools: boolean;
      revision: number;
      is_sandbox: boolean;
    }>(`/api/v1/agents/${encodeURIComponent(id)}/tool-policy`),
  setAgentToolPolicy: (id: string, allow: boolean, revision: number) =>
    request<{
      agent_allow_tools: boolean;
      revision: number;
      is_sandbox: boolean;
    }>(`/api/v1/agents/${encodeURIComponent(id)}/tool-policy`, {
      method: "PATCH",
      body: JSON.stringify({ allow_tools: allow, expected_revision: revision }),
    }),
  groupToolPolicy: (id: string) =>
    request<{
      group_allow_tools: boolean;
      revision: number;
      is_sandbox: boolean;
    }>(`/api/v1/groups/${encodeURIComponent(id)}/tool-policy`),
  setGroupToolPolicy: (id: string, allow: boolean, revision: number) =>
    request<{
      group_allow_tools: boolean;
      revision: number;
      is_sandbox: boolean;
    }>(`/api/v1/groups/${encodeURIComponent(id)}/tool-policy`, {
      method: "PATCH",
      body: JSON.stringify({ allow_tools: allow, expected_revision: revision }),
    }),
  updateAgent: (
    id: string,
    body: { name?: string; instructions?: string; personality?: string },
  ) =>
    request<Agent>(`/api/v1/agents/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  archiveAgent: (id: string) =>
    request<void>(`/api/v1/agents/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  groups: () => list<Group>("/api/v1/groups"),
  updateGroup: (id: string, body: { name?: string; leader_id?: string }) =>
    request<Group>(`/api/v1/groups/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  setGroupMember: (id: string, agentId: string, member: boolean) =>
    request<void>(
      `/api/v1/groups/${encodeURIComponent(id)}/members/${encodeURIComponent(agentId)}`,
      { method: member ? "PUT" : "DELETE" },
    ),
  archiveGroup: (id: string) =>
    request<void>(`/api/v1/groups/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  conversations: () => list<Conversation>("/api/v1/conversations"),
  conversation: (id: string) =>
    request<Conversation>(`/api/v1/conversations/${encodeURIComponent(id)}`),
  archiveConversation: (id: string) =>
    request<void>(`/api/v1/conversations/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  messages: (id: string, before: number | "latest" = "latest") =>
    request<Page<Message>>(
      `/api/v1/conversations/${encodeURIComponent(id)}/messages?before=${before}&limit=200`,
    ),
  members: (id: string) =>
    list<Member>(`/api/v1/groups/${encodeURIComponent(id)}/members`),
  createAgent: (body: {
    name: string;
    tool?: string;
    runtime?: string;
    instructions?: string;
    personality?: string;
    model_id?: string;
    profile_id?: string;
    profile_generation?: number;
  }) =>
    request<Agent>("/api/v1/agents", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  createGroup: (body: {
    name: string;
    member_ids: string[];
    native?: boolean;
    // Optional at creation; the server requires it to be a member.
    leader_id?: string;
  }) =>
    request<Group>("/api/v1/groups", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  createConversation: (body: { agent_id: string; title: string }) =>
    request<Conversation>("/api/v1/conversations", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  tasks: (groupId: string) =>
    list<Task>(`/api/v1/groups/${encodeURIComponent(groupId)}/tasks?limit=200`),
  mission: async (groupId: string): Promise<Mission | null> => {
    try {
      return await request<Mission | null>(
        `/api/v1/groups/${encodeURIComponent(groupId)}/mission`,
      );
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) return null;
      throw error;
    }
  },
  createMission: (
    groupId: string,
    body: { title: string; description: string },
  ) =>
    request<Mission>(`/api/v1/groups/${encodeURIComponent(groupId)}/mission`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  goals: (groupId: string) =>
    list<Goal>(`/api/v1/groups/${encodeURIComponent(groupId)}/goals`),
  checkpoint: (groupId: string) =>
    request<GroupCheckpoint | { checkpoint: null }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/checkpoint`,
    ),
  checkpointHistory: (groupId: string, after = 0, limit = 100) =>
    request<{ items: GroupCheckpoint[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/checkpoint/history?after=${after}&limit=${limit}`,
    ),
  createCheckpoint: (
    groupId: string,
    body: Pick<
      GroupCheckpoint,
      "objective" | "constraints" | "artifact_refs" | "open_questions"
    >,
  ) =>
    request<GroupCheckpoint>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/checkpoint`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  reviewCheckpoint: (
    checkpoint: GroupCheckpoint,
    decision: "approve" | "reject",
  ) =>
    request<GroupCheckpoint>(
      `/api/v1/checkpoints/${encodeURIComponent(checkpoint.id)}/review`,
      {
        method: "POST",
        body: JSON.stringify({
          decision,
          expected_revision: checkpoint.revision,
        }),
      },
    ),
  blackboard: (groupId: string) =>
    request<{ items: GroupBlackboardEntry[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/blackboard`,
    ),
  setBlackboard: (
    groupId: string,
    entry: Pick<GroupBlackboardEntry, "key" | "value" | "revision">,
  ) =>
    request<GroupBlackboardEntry>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/blackboard`,
      {
        method: "POST",
        body: JSON.stringify({
          key: entry.key,
          value: entry.value,
          expected_revision: entry.revision,
        }),
      },
    ),
  reflectionControl: (groupId: string) =>
    request<ReflectionControl>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/reflection-control`,
    ),
  setReflectionControl: (
    groupId: string,
    control: Pick<
      ReflectionControl,
      "enabled" | "daily_run_limit" | "revision"
    >,
  ) =>
    request<ReflectionControl>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/reflection-control`,
      {
        method: "PATCH",
        body: JSON.stringify({
          enabled: control.enabled,
          daily_run_limit: control.daily_run_limit,
          expected_revision: control.revision,
        }),
      },
    ),
  reflections: (groupId: string, limit = 100) =>
    request<{ items: ReflectionRequest[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/reflections?after=0&limit=${limit}`,
    ),
  completeReflection: (
    reflectionId: string,
    body: {
      worker: string;
      status: string;
      result?: string;
      error_code?: string;
    },
  ) =>
    request<ReflectionRequest>(
      `/api/v1/reflections/${encodeURIComponent(reflectionId)}/complete`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  captureReflectionMemory: (
    reflectionId: string,
    body: { content: string; sensitivity: string },
  ) =>
    request<Memory>(
      `/api/v1/reflections/${encodeURIComponent(reflectionId)}/memory`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  createStrategyProposal: (
    reflectionId: string,
    body: { title: string; proposal: string },
  ) =>
    request<StrategyProposal>(
      `/api/v1/reflections/${encodeURIComponent(reflectionId)}/strategy`,
      {
        method: "POST",
        body: JSON.stringify({ ...body, reflection_id: reflectionId }),
      },
    ),
  reviewStrategyProposal: (
    proposal: StrategyProposal,
    decision: "approve" | "reject",
  ) =>
    request<StrategyProposal>(
      `/api/v1/strategy-proposals/${encodeURIComponent(proposal.id)}/review`,
      {
        method: "POST",
        body: JSON.stringify({
          decision,
          expected_revision: proposal.revision,
        }),
      },
    ),
  // A group has no charter until the Owner writes one, and the service answers 404
  // for that. Mapping it to null keeps the knowledge panel usable on a fresh group
  // instead of showing an error banner for a normal state.
  groupCharter: async (groupId: string): Promise<GroupCharter | null> => {
    try {
      return await request<GroupCharter>(
        `/api/v1/groups/${encodeURIComponent(groupId)}/charter`,
      );
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) return null;
      throw error;
    }
  },
  setGroupCharter: (
    groupId: string,
    body: Partial<GroupCharter> & { expected_revision: number },
  ) =>
    request<GroupCharter>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/charter`,
      { method: "PATCH", body: JSON.stringify(body) },
    ),
  groupProposals: (groupId: string, limit = 50) =>
    request<{ items: GroupProposal[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/proposals?after=0&limit=${limit}`,
    ),
  createGroupProposal: (
    groupId: string,
    body: { title: string; body: string },
  ) =>
    request<GroupProposal>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/proposals`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  transitionGroupProposal: (
    proposal: GroupProposal,
    status: string,
    decision = "",
    decision_basis = "",
  ) =>
    request<GroupProposal>(
      `/api/v1/proposals/${encodeURIComponent(proposal.id)}`,
      {
        method: "PATCH",
        body: JSON.stringify({
          status,
          decision,
          decision_basis,
          expected_revision: proposal.revision,
        }),
      },
    ),
  groupCapabilities: (
    groupId: string,
    body: { tag: string; description: string; constraints?: string },
  ) =>
    request<GroupCapability>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/capabilities`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  listGroupCapabilities: (groupId: string, limit = 50) =>
    request<{ items: GroupCapability[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/capabilities?after=0&limit=${limit}`,
    ),
  discoverCapabilities: (groupId: string, tag = "", limit = 20) =>
    request<{ items: GroupCapability[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/capabilities/discover?tag=${encodeURIComponent(tag)}&limit=${limit}`,
    ),
  createCrossGroupRequest: (
    groupId: string,
    body: { capability_id: string; title: string; request_text: string },
  ) =>
    request<CrossGroupRequest>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/cross-group-requests`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  crossGroupRequests: (groupId: string, limit = 50) =>
    request<{ items: CrossGroupRequest[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/cross-group-requests?after=0&limit=${limit}`,
    ),
  crossGroupExchanges: (groupId: string, limit = 50) =>
    request<{ items: CrossGroupExchange[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/cross-group-exchanges?after=0&limit=${limit}`,
    ),
  reviewCrossGroupRequest: (
    item: CrossGroupRequest,
    status: "accepted" | "rejected",
  ) =>
    request<CrossGroupRequest>(
      `/api/v1/cross-group-requests/${encodeURIComponent(item.id)}/review`,
      {
        method: "POST",
        body: JSON.stringify({ status, expected_revision: item.revision }),
      },
    ),
  offerCrossGroupExchange: (requestId: string, artifactId: string) =>
    request<CrossGroupExchange>(
      `/api/v1/cross-group-requests/${encodeURIComponent(requestId)}/exchange`,
      { method: "POST", body: JSON.stringify({ artifact_id: artifactId }) },
    ),
  reviewCrossGroupExchange: (
    item: CrossGroupExchange,
    status: "accepted" | "rejected" | "revoked",
  ) =>
    request<CrossGroupExchange>(
      `/api/v1/cross-group-exchanges/${encodeURIComponent(item.id)}/review`,
      {
        method: "POST",
        body: JSON.stringify({ status, expected_revision: item.revision }),
      },
    ),
  groupStrategyPolicy: (groupId: string) =>
    request<GroupStrategyPolicy>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/strategy`,
    ),
  groupStrategyHistory: (groupId: string, limit = 50) =>
    request<{ items: P2StrategyHistory[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/strategy/history?after=0&limit=${limit}`,
    ),
  applyGroupStrategy: (
    groupId: string,
    body: {
      proposal_id: string;
      policy_text: string;
      expected_revision: number;
    },
  ) =>
    request<GroupStrategyPolicy>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/strategy/apply`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  rollbackGroupStrategy: (
    groupId: string,
    body: { history_id: string; expected_revision: number },
  ) =>
    request<GroupStrategyPolicy>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/strategy/rollback`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  feishuBindings: (groupId: string) =>
    request<{ items: FeishuBinding[] }>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/feishu-bindings`,
    ),
  bindFeishuGroup: (groupId: string, chatId: string) =>
    request<FeishuBinding>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/feishu-bindings`,
      { method: "POST", body: JSON.stringify({ chat_id: chatId }) },
    ),
  revokeFeishuBinding: (binding: FeishuBinding) =>
    request<FeishuBinding>(
      `/api/v1/feishu-bindings/${encodeURIComponent(binding.id)}/revoke`,
      {
        method: "POST",
        body: JSON.stringify({ expected_revision: binding.revision }),
      },
    ),
  drive: (agentId: string) =>
    request<Drive>(`/api/v1/agents/${encodeURIComponent(agentId)}/drive`),
  driveCandidate: (goalId: string, agentId: string) =>
    request<DriveSelection>(
      `/api/v1/goals/${encodeURIComponent(goalId)}/drive-candidate/${encodeURIComponent(agentId)}`,
    ),
  dispatchDriveCandidate: (
    goalId: string,
    agentId: string,
    candidate: DriveTaskCandidate,
  ) =>
    request<SchedulerJob>(
      `/api/v1/goals/${encodeURIComponent(goalId)}/drive-candidate/${encodeURIComponent(agentId)}/dispatch`,
      { method: "POST", body: JSON.stringify(candidate) },
    ),
  updateDrive: (agentId: string, drive: DrivePatch) =>
    request<Drive>(`/api/v1/agents/${encodeURIComponent(agentId)}/drive`, {
      method: "PATCH",
      body: JSON.stringify(drive),
    }),
  createGoal: (
    groupId: string,
    body: {
      title: string;
      objective: string;
      acceptance_criteria: string[];
      mission_id?: string;
    },
  ) =>
    request<Goal>(`/api/v1/groups/${encodeURIComponent(groupId)}/goals`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  transitionGoal: (goal: Goal, action: string) =>
    request<Goal>(`/api/v1/goals/${encodeURIComponent(goal.id)}/transition`, {
      method: "POST",
      body: JSON.stringify({ action, expected_revision: goal.revision }),
    }),
  goalBudget: (goalId: string) =>
    request<GoalBudget>(`/api/v1/goals/${encodeURIComponent(goalId)}/budget`),
  setGoalBudget: (
    budget: GoalBudget,
    daily_run_limit: number | null,
    daily_cost_limit_usd: number | null,
  ) =>
    request<GoalBudget>(
      `/api/v1/goals/${encodeURIComponent(budget.goal_id)}/budget`,
      {
        method: "PATCH",
        body: JSON.stringify({
          expected_revision: budget.revision,
          daily_run_limit,
          daily_cost_limit_usd,
        }),
      },
    ),
  goalLoop: (goalId: string) =>
    request<GoalLoopControl>(
      `/api/v1/goals/${encodeURIComponent(goalId)}/loop`,
    ),
  setGoalLoop: (
    loop: GoalLoopControl,
    policy: Pick<
      GoalLoopControl,
      | "failure_limit"
      | "base_backoff_seconds"
      | "max_backoff_seconds"
      | "no_progress_seconds"
    >,
  ) =>
    request<GoalLoopControl>(
      `/api/v1/goals/${encodeURIComponent(loop.goal_id)}/loop`,
      {
        method: "PATCH",
        body: JSON.stringify({ expected_revision: loop.revision, ...policy }),
      },
    ),
  groupControl: (groupId: string) =>
    request<GroupControl>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/control`,
    ),
  setGroupControl: (
    groupId: string,
    control: GroupControl,
    state: "running" | "paused" | "stopped",
    reason: string,
  ) =>
    request<GroupControl>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/control`,
      {
        method: "PATCH",
        body: JSON.stringify({
          state,
          reason,
          expected_revision: control.revision,
        }),
      },
    ),
  nativeAutonomyPolicy: (groupId: string) =>
    request<NativeAutonomyPolicy>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/native-autonomy`,
    ),
  setNativeAutonomyPolicy: (
    groupId: string,
    policy: NativeAutonomyPolicy,
    enabled: boolean,
  ) =>
    request<NativeAutonomyPolicy>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/native-autonomy`,
      {
        method: "PATCH",
        body: JSON.stringify({
          enabled,
          expected_revision: policy.revision,
        }),
      },
    ),
  createJob: (
    groupId: string,
    body: {
      goal_id: string;
      agent_id: string;
      event_key: string;
      payload: Record<string, unknown>;
    },
  ) =>
    request<SchedulerJob>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/jobs`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  jobs: (groupId: string) =>
    list<SchedulerJob>(`/api/v1/groups/${encodeURIComponent(groupId)}/jobs`),
  cancelJob: (jobId: string) =>
    request<SchedulerJob>(`/api/v1/jobs/${encodeURIComponent(jobId)}/cancel`, {
      method: "POST",
    }),
  resolveExpiredJob: (job: Pick<SchedulerJob, "id" | "fence">) =>
    request<SchedulerJob>(
      `/api/v1/jobs/${encodeURIComponent(job.id)}/resolve`,
      {
        method: "POST",
        body: JSON.stringify({
          action: "reconcile",
          expected_fence: job.fence,
        }),
      },
    ),
  artifacts: (groupId: string) =>
    list<Artifact>(`/api/v1/groups/${encodeURIComponent(groupId)}/artifacts`),
  importTestReceipt: (id: string, file: File) =>
    request<{ execution_id: string; exit_code: number }>(
      `/api/v1/artifacts/${encodeURIComponent(id)}/test-receipts`,
      { method: "POST", body: file },
    ),
  verifyArtifactJSON: (id: string, file: File) =>
    request<{ passed: boolean }>(
      `/api/v1/artifacts/${encodeURIComponent(id)}/checks/json`,
      {
        method: "PUT",
        headers: { "Content-Type": "application/octet-stream" },
        body: file,
      },
    ),
  reviewArtifact: (
    artifact: Artifact,
    decision: "approve" | "reject",
    note: string,
  ) =>
    request<Artifact>(
      `/api/v1/artifacts/${encodeURIComponent(artifact.id)}/review`,
      {
        method: "POST",
        body: JSON.stringify({
          decision,
          note,
          expected_revision: artifact.revision,
        }),
      },
    ),
  approvals: (groupId: string) =>
    list<ApprovalRequest>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/approvals`,
    ),
  reviewApproval: (
    approval: ApprovalRequest,
    decision: "approve" | "reject",
    note: string,
  ) =>
    request<ApprovalRequest>(
      `/api/v1/approvals/${encodeURIComponent(approval.id)}/review`,
      {
        method: "POST",
        body: JSON.stringify({
          decision,
          note,
          expected_revision: approval.revision,
        }),
      },
    ),
  revokeApproval: (approval: ApprovalRequest, note: string) =>
    request<ApprovalRequest>(
      `/api/v1/approvals/${encodeURIComponent(approval.id)}/revoke`,
      {
        method: "POST",
        body: JSON.stringify({
          note,
          expected_revision: approval.revision,
        }),
      },
    ),
  workspaces: (groupId: string) =>
    list<Workspace>(`/api/v1/groups/${encodeURIComponent(groupId)}/workspaces`),
  createTask: (
    groupId: string,
    body: {
      title: string;
      work_type: string;
      target: string;
      target_version: string;
      lane: string;
      conversation_id?: string;
      required_check?: "utf8-json-syntax/v1";
      required_test?: "go-test/v1";
      native_agent_id?: string;
      variant?: string;
      workspace_root_id?: string;
      resource_path?: string;
      goal_id?: string;
    },
  ) =>
    request<Task>(`/api/v1/groups/${encodeURIComponent(groupId)}/tasks`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  resolveTask: (taskId: string, action: "reset" | "cancel") =>
    request<Task>(`/api/v1/tasks/${encodeURIComponent(taskId)}/resolve`, {
      method: "POST",
      body: JSON.stringify({ action }),
    }),
  memories: (scope: string, id = "") => {
    const params = new URLSearchParams({ scope_type: scope, limit: "200" });
    if (scope === "agent") params.set("agent_id", id);
    if (scope === "group") params.set("group_id", id);
    if (scope === "membership") {
      const [groupId, agentId] = id.split("|");
      params.set("group_id", groupId ?? "");
      params.set("agent_id", agentId ?? "");
    }
    if (scope === "session") params.set("session_id", id);
    return list<Memory>(`/api/v1/memories?${params}`);
  },
  reviewMemoryBatch: (items: MemoryBatchDecision[]) =>
    request<MemoryBatchResult>(`/api/v1/memories/review-batch`, {
      method: "POST",
      body: JSON.stringify({ items }),
    }),
  createMemory: (body: {
    scope_type: string;
    agent_id?: string;
    group_id?: string;
    session_id?: string;
    kind: string;
    content: string;
    status: string;
    sensitivity: string;
    tags: string[];
  }) =>
    request<Memory>("/api/v1/memories", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateMemory: (
    id: string,
    expectedRevision: number,
    patch: Partial<Pick<Memory, "content" | "status" | "sensitivity" | "tags">>,
  ) =>
    request<Memory>(`/api/v1/memories/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ expected_revision: expectedRevision, ...patch }),
    }),
  createThread: (groupId: string, title: string) =>
    request<Conversation>(
      `/api/v1/groups/${encodeURIComponent(groupId)}/conversations`,
      {
        method: "POST",
        body: JSON.stringify({ title }),
      },
    ),
  send: (
    conversationId: string,
    content: string,
    mentions: string[],
    key: string,
    attachments: string[] = [],
    replyTo = "",
    contextRefs: ContextRef[] = [],
  ) =>
    request<{
      message: Message;
      run?: Run | null;
      runs: Run[];
      replayed: boolean;
    }>(`/api/v1/conversations/${encodeURIComponent(conversationId)}/messages`, {
      method: "POST",
      headers: { "Idempotency-Key": key },
      body: JSON.stringify({
        content,
        mentions,
        attachments,
        reply_to: replyTo,
        context_refs: contextRefs,
      }),
    }),
  uploadAttachment: (conversationId: string, file: File) =>
    request<Attachment>(
      `/api/v1/conversations/${encodeURIComponent(conversationId)}/attachments`,
      {
        method: "POST",
        headers: {
          "Content-Type": file.type || "application/octet-stream",
          "X-GroupBot-Filename": file.name,
        },
        body: file,
      },
    ),
  attachmentBlob: async (id: string): Promise<Blob> => {
    // Blob download keeps the bearer token in a header, which <img src> cannot
    // do; the caller turns the result into an object URL.
    const headers = new Headers();
    const token = getToken();
    if (token) headers.set("Authorization", `Bearer ${token}`);
    const response = await fetch(
      `/api/v1/attachments/${encodeURIComponent(id)}`,
      { headers, credentials: "same-origin" },
    );
    if (!response.ok)
      throw new ApiError(
        response.status,
        "attachment_failed",
        tNow("api.attachmentFailed"),
      );
    return response.blob();
  },
  messageAttachments: (messageId: string) =>
    list<Attachment>(
      `/api/v1/messages/${encodeURIComponent(messageId)}/attachments`,
    ),
  cancel: (runId: string) =>
    request<Run>(`/api/v1/runs/${encodeURIComponent(runId)}/cancel`, {
      method: "POST",
    }),
  runState: (id: string) =>
    request<{
      cursor: number;
      runs: Run[];
      previews: Record<string, string>;
      preview_truncated: Record<string, boolean>;
    }>(`/api/v1/conversations/${encodeURIComponent(id)}/run-state`),
  eventsUrl: (conversationId: string) =>
    `/api/v1/conversations/${encodeURIComponent(conversationId)}/events`,
  eventPage: (conversationId: string, after: number | "latest") =>
    request<Page<Event>>(
      `${api.eventsUrl(conversationId)}?after=${after}&limit=200`,
    ),
};
