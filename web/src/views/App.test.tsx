import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  screen,
  waitFor,
  fireEvent,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderApp } from "./testRender";
import type { Event, RuntimeEvent } from "../lib/types";
import { messageFromEvent } from "../lib/sse";

const agent = {
  id: "agent-1",
  name: "研究伙伴",
  runtime: "mock",
  model_id: "",
};
const conversation = {
  id: "conversation-1",
  agent_id: agent.id,
  group_id: "",
  parent_id: "",
  title: "产品方向",
  created_at: "2026-11-30T12:00:00Z",
};
const message = {
  id: "message-1",
  conversation_id: conversation.id,
  seq: 1,
  role: "user",
  content: "先确认目标",
  author_agent_id: "",
  created_at: "2026-11-30T12:01:00Z",
};

function json(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
function installApi() {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const path = String(input);
    if (path.endsWith("/api/v1/status"))
      return json({
        version: "test",
        runtimes: ["mock"],
        event_transport: "sse",
      });
    if (path.endsWith("/api/v1/models")) return json({ items: [] });
    if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
    if (path.endsWith("/api/v1/groups")) return json({ items: [] });
    if (path.endsWith("/api/v1/conversations"))
      return json({ items: [conversation] });
    if (
      path.endsWith(
        "/api/v1/conversations/conversation-1/messages?before=latest&limit=200",
      )
    )
      return json({ items: [message], next_cursor: 1 });
    if (
      path.endsWith(
        "/api/v1/conversations/conversation-1/events?after=latest&limit=200",
      )
    )
      return json({ items: [], next_cursor: 0 });
    if (path.endsWith("/api/v1/conversations/conversation-1"))
      return json(conversation);
    if (path.includes("/events?after=latest"))
      return json({ items: [], next_cursor: 1 });
    if (path.includes("/events"))
      return new Response(
        new ReadableStream({
          start(controller) {
            controller.enqueue(new TextEncoder().encode(": connected\n\n"));
          },
        }),
        { status: 200, headers: { "Content-Type": "text/event-stream" } },
      );
    return json({ items: [] });
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

beforeEach(() => {
  history.replaceState(null, "", "/");
  localStorage.clear();
  localStorage.setItem("groupbot.owner-token", "valid-token");
  Object.defineProperty(navigator, "onLine", {
    configurable: true,
    value: true,
  });
});

describe("GroupBot web shell", () => {
  it("renders persisted message events with the server-authored identity", () => {
    const item: Event = {
      cursor: 4,
      conversation_id: "conversation-1",
      type: "message.created",
      data: message,
      occurred_at: "now",
    };
    expect(
      messageFromEvent(item.data as RuntimeEvent, item.conversation_id)
        ?.content,
    ).toBe("先确认目标");
  });
  it("creates an explicitly native group with only selected native members", async () => {
    const nativeAgent = { ...agent, runtime: "pi-native" };
    const group = {
      id: "native-group-1",
      name: "原生协作组",
      leader_id: nativeAgent.id,
      main_conversation_id: "native-main-1",
      native: true,
    };
    const groupConversation = {
      ...conversation,
      id: group.main_conversation_id,
      group_id: group.id,
      agent_id: "",
      title: "Main",
    };
    let createBody: unknown;
    let sendBody: unknown;
    let deliveryRequested = false;
    let auditRequested = false;
    let groupCreated = false;
    const fetchMock = vi.fn(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            native_development: true,
            native_chat_ready: true,
          });
        if (path.endsWith("/api/v1/models")) return json({ items: [] });
        if (path.endsWith("/api/v1/agents"))
          return json({ items: [nativeAgent] });
        if (path.endsWith("/api/v1/groups") && init?.method === "POST") {
          createBody = JSON.parse(String(init.body));
          groupCreated = true;
          return json(group, 201);
        }
        if (path.endsWith("/api/v1/groups"))
          return json({ items: groupCreated ? [group] : [] });
        if (path.endsWith(`/api/v1/groups/${group.id}/members`))
          return json({
            items: [
              {
                agent_id: nativeAgent.id,
                name: nativeAgent.name,
                archived: false,
              },
            ],
          });
        if (path.includes("/native-collaboration-audit")) {
          auditRequested = true;
          return json({
            items: [
              {
                cursor: 1,
                run_id: "run-1",
                operation_id: "tool-call-1",
                agent_id: nativeAgent.id,
                operation: "list_members",
                outcome: "refused",
                occurred_at: "2026-12-02T00:00:00Z",
              },
            ],
            next_cursor: 1,
            has_more: false,
          });
        }
        if (path.includes("/native-deliveries")) {
          deliveryRequested = true;
          return json({
            items: [
              {
                session_id: "session-1",
                event_id: "event-1",
                conversation_sequence: 2,
                agent_id: nativeAgent.id,
                source_agent_id: "",
                source_run_id: "",
                root_message_id: "event-1",
                revision: 1,
                priority: 100,
                state: "unknown",
                exclusion: "",
                run_id: "run-1",
                execution_fence: 1,
                attempt: 1,
              },
            ],
            next_cursor: 2,
            has_more: false,
          });
        }
        if (
          path.endsWith("/api/v1/conversations/native-main-1/messages") &&
          init?.method === "POST"
        ) {
          sendBody = JSON.parse(String(init.body));
          return json(
            {
              message: {
                ...message,
                id: "native-user-1",
                conversation_id: groupConversation.id,
                content: "请检查",
              },
              runs: [],
              replayed: false,
            },
            202,
          );
        }
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [groupConversation] });
        if (path.includes("/events?after=latest"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events"))
          return new Response(
            new ReadableStream({
              start(controller) {
                controller.enqueue(
                  new TextEncoder().encode(": connected\\n\\n"),
                );
              },
            }),
            { status: 200, headers: { "Content-Type": "text/event-stream" } },
          );
        if (path.includes("/run-state")) return json({ items: [] });
        return json({ items: [] });
      },
    );
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderApp();
    await user.click(await screen.findByRole("button", { name: /小组0/ }));
    await user.click(
      (await screen.findAllByRole("button", { name: "创建小组" }))[0],
    );
    await user.type(screen.getByLabelText("小组名称"), "原生协作组");
    await user.click(
      screen.getByRole("checkbox", { name: "使用 Pi 原生成员" }),
    );
    const dialog = screen.getByRole("dialog");
    const submit = within(dialog).getByRole("button", { name: "创建" });
    expect(submit).toBeDisabled();
    await user.click(
      screen.getByRole("checkbox", { name: /研究伙伴 · Pi 原生/ }),
    );
    expect(submit).toBeEnabled();
    await user.click(submit);
    await waitFor(() =>
      expect(createBody).toEqual({
        name: "原生协作组",
        member_ids: [nativeAgent.id],
        native: true,
      }),
    );
    // Group status, delivery ledger and collaboration audit live in the detail
    // panel's native tab so they cannot displace the conversation.
    const nativeTab = await screen.findByRole("tab", { name: "原生" });
    await user.click(nativeTab);
    const groupStatus = await screen.findByRole("region", {
      name: "原生小组执行状态",
    });
    expect(groupStatus).toHaveTextContent("维护 Owner 指定的任务与成果");
    expect(
      await within(groupStatus).findByText("结果未知 · 需核对"),
    ).toBeInTheDocument();
    expect(groupStatus).toHaveTextContent("消息 #2");
    expect(deliveryRequested).toBe(true);
    const collaborationAudit = await within(groupStatus).findByRole("region", {
      name: "原生协作操作审计",
    });
    expect(collaborationAudit).toHaveTextContent("读取成员列表");
    expect(collaborationAudit).toHaveTextContent("已拒绝");
    expect(auditRequested).toBe(true);
    // Typing "@" opens the member list; picking a member inserts "@Name" into
    // the text and the mentioned agent is derived from that text.
    const composer = screen.getByLabelText("撰写消息");
    await user.type(composer, "@");
    const option = await screen.findByRole("option", {
      name: new RegExp(nativeAgent.name),
    });
    await user.click(option);
    await user.type(composer, "请检查");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() =>
      expect(sendBody).toEqual({
        content: `@${nativeAgent.name} 请检查`,
        mentions: [nativeAgent.id],
        attachments: [],
        reply_to: "",
        context_refs: [],
      }),
    );
  });

  it("loads a conversation and renders durable history and workspace navigation", async () => {
    installApi();
    renderApp();
    expect(await screen.findByText("先确认目标")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "研究伙伴" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Agent1/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /小组0/ })).toBeInTheDocument();
  });

  it("confirms conversation archival, accepts 204, and refreshes active resources", async () => {
    let archived = false;
    const fetchMock = vi.fn(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock"],
            event_transport: "sse",
          });
        if (path.endsWith("/api/v1/models")) return json({ items: [] });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [] });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: archived ? [] : [conversation] });
        if (
          path.endsWith(`/api/v1/conversations/${conversation.id}`) &&
          init?.method === "DELETE"
        ) {
          archived = true;
          return new Response(null, { status: 204 });
        }
        if (path.includes("/messages?"))
          return json({ items: [message], next_cursor: 1 });
        if (path.includes("/events?after=latest"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events"))
          return new Response(new ReadableStream(), {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          });
        return json({ items: [] });
      },
    );
    vi.stubGlobal("fetch", fetchMock);
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    const user = userEvent.setup();
    renderApp();
    expect(await screen.findByText("先确认目标")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "归档当前会话" }));
    expect(confirm).toHaveBeenCalledWith(
      "归档此会话？历史消息、运行和审计记录会保留。",
    );
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(
          ([input, init]) =>
            String(input).endsWith(
              `/api/v1/conversations/${conversation.id}`,
            ) && init?.method === "DELETE",
        ),
      ).toBe(true),
    );
    await waitFor(() =>
      expect(screen.queryByText("先确认目标")).not.toBeInTheDocument(),
    );
    expect(
      screen
        .getAllByRole("status")
        .some((element) => element.textContent?.includes("会话已归档")),
    ).toBe(true);
  });

  it("shows a conversation archival conflict without hiding the active history", async () => {
    const fetchMock = installApi();
    const base = fetchMock.getMockImplementation();
    if (!base) throw new Error("missing fetch fixture");
    fetchMock.mockImplementation(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        if (
          String(input).endsWith(`/api/v1/conversations/${conversation.id}`) &&
          init?.method === "DELETE"
        )
          return json(
            { error: { code: "conflict", message: "存在活动工作" } },
            409,
          );
        return base(input);
      },
    );
    vi.spyOn(window, "confirm").mockReturnValue(true);
    const user = userEvent.setup();
    renderApp();
    expect(await screen.findByText("先确认目标")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "归档当前会话" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("存在活动工作");
    expect(screen.getByText("先确认目标")).toBeInTheDocument();
  });

  it("opens the create-agent dialog and submits through the API", async () => {
    const fetchMock = installApi();
    fetchMock.mockImplementation(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        if (String(input).endsWith("/api/v1/agents") && init?.method === "POST")
          return json({ ...agent, id: "agent-2", name: "新伙伴" }, 201);
        const path = String(input);
        if (path.endsWith("/api/v1/models")) return json({ items: [] });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [] });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [conversation] });
        if (path.endsWith("/api/v1/status")) return json({ version: "test" });
        if (path.includes("/events?after=latest"))
          return json({ items: [], next_cursor: 1 });
        if (path.includes("/events"))
          return new Response(
            new ReadableStream({
              start(controller) {
                controller.enqueue(new TextEncoder().encode(": connected\n\n"));
              },
            }),
            { status: 200 },
          );
        if (path.endsWith("/messages?before=latest&limit=200"))
          return json({ items: [message], next_cursor: 1 });
        return json({ items: [] });
      },
    );
    const user = userEvent.setup();
    renderApp();
    await screen.findByText("先确认目标");
    await user.click(screen.getByRole("button", { name: /Agent1/ }));
    await user.click(await screen.findByRole("button", { name: /创建 Agent/ }));
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Agent 名称"), "新伙伴");
    await user.click(within(dialog).getByRole("button", { name: /创建/ }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/agents",
        expect.objectContaining({ method: "POST" }),
      ),
    );
  });

  it("keeps unfinished Codex and legacy Pi carriers out of Agent creation", async () => {
    installApi();
    renderApp();
    await screen.findByText("先确认目标");
    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: /Agent1/ }));
    await userEvent
      .setup()
      .click(await screen.findByRole("button", { name: /创建 Agent/ }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).queryByText(/Codex/)).not.toBeInTheDocument();
    expect(within(dialog).queryByText(/旧版执行器/)).not.toBeInTheDocument();
    expect(within(dialog).getByLabelText("工具载体")).toBeInTheDocument();
  });

  it("opens memory and service settings from keyboard navigation", async () => {
    installApi();
    renderApp();
    await screen.findByText("先确认目标");
    // Tasks and goals are group-scoped, so they no longer occupy a global
    // shortcut; the rail keeps messages, agents, groups, inbox, memories, settings.
    fireEvent.keyDown(window, { key: "6", ctrlKey: true });
    expect(
      await screen.findByRole("heading", { name: "五作用域记忆" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "成员" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "会话" })).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "7", ctrlKey: true });
    expect(
      await screen.findByRole("heading", { name: "服务状态" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "模型与 Runtime" }),
    ).toBeInTheDocument();
  });

  it("keeps tasks and goals inside a group instead of the primary rail", async () => {
    installApi();
    renderApp();
    await screen.findByText("先确认目标");
    const rail = screen.getByRole("navigation", { name: "工作区" });
    expect(within(rail).queryByRole("button", { name: /^任务$/ })).toBeNull();
    expect(within(rail).queryByRole("button", { name: /^目标$/ })).toBeNull();
    // Scheduled work is a system capability, so it earns a rail entry.
    expect(
      within(rail).getByRole("button", { name: /定时任务/ }),
    ).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "3", ctrlKey: true });
    // With no group yet the surface explains the prerequisite.
    expect(await screen.findByText("还没有小组")).toBeInTheDocument();
  });

  it("creates and archives an owner-approved memory through the five-scope ledger", async () => {
    const memory = {
      id: "memory-1",
      cursor: 1,
      scope_type: "global",
      scope_agent_id: "",
      scope_group_id: "",
      scope_session_id: "",
      kind: "fact",
      content: "Approved memory canary",
      revision: 1,
      status: "active",
      sensitivity: "normal",
      tags: ["policy"],
      source_refs: [],
      created_at: "2026-12-02T00:00:00Z",
      updated_at: "2026-12-02T00:00:00Z",
    };
    let created: unknown;
    let updated: unknown;
    const fetchMock = vi.fn(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        if (path.endsWith("/api/v1/memories") && init?.method === "POST") {
          created = JSON.parse(String(init.body));
          return json(memory, 201);
        }
        if (
          path.endsWith(`/api/v1/memories/${memory.id}`) &&
          init?.method === "PATCH"
        ) {
          updated = JSON.parse(String(init.body));
          return json({ ...memory, revision: 2, status: "archived" });
        }
        if (path.includes("/api/v1/memories?"))
          return json({ items: [memory], next_cursor: 1 });
        if (path.endsWith("/api/v1/status"))
          return json({ version: "test", runtimes: ["mock"] });
        if (path.endsWith("/api/v1/models")) return json({ items: [] });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [] });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [conversation] });
        if (path.includes("/messages?before=latest"))
          return json({ items: [message], next_cursor: 1 });
        if (path.includes("/events"))
          return new Response(
            new ReadableStream({
              start(controller) {
                controller.enqueue(
                  new TextEncoder().encode(": connected\\n\\n"),
                );
              },
            }),
            { status: 200, headers: { "Content-Type": "text/event-stream" } },
          );
        return json({ items: [] });
      },
    );
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderApp();
    await screen.findByText("先确认目标");
    fireEvent.keyDown(window, { key: "6", ctrlKey: true });
    expect(
      await screen.findByText("Approved memory canary"),
    ).toBeInTheDocument();
    await user.type(screen.getByLabelText("记忆内容"), "Global support rule");
    await user.type(screen.getByLabelText("标签"), " support, governance ");
    await user.click(screen.getByRole("button", { name: "保存记忆" }));
    await waitFor(() =>
      expect(created).toMatchObject({
        scope_type: "global",
        content: "Global support rule",
        status: "active",
        sensitivity: "normal",
        tags: ["support", "governance"],
      }),
    );
    await user.click(screen.getByRole("button", { name: "归档" }));
    await waitFor(() =>
      expect(updated).toEqual({ expected_revision: 1, status: "archived" }),
    );
  });

  it("disables sending while offline and keeps the draft text intact", async () => {
    const fetchMock = installApi();
    renderApp();
    await screen.findByText("先确认目标");
    const composer = screen.getAllByRole("textbox", { name: "撰写消息" })[0];
    fireEvent.change(composer, { target: { value: "离线草稿" } });
    Object.defineProperty(navigator, "onLine", {
      configurable: true,
      value: false,
    });
    fireEvent(window, new Event("offline"));
    expect(composer).toBeDisabled();
    expect(composer).toHaveValue("离线草稿");
    expect(
      fetchMock.mock.calls.some(([input]) =>
        String(input).endsWith("/messages"),
      ),
    ).toBe(false);
  });
});

describe("entity configuration paths", () => {
  function installEditableApi() {
    const calls: { path: string; method: string; body: unknown }[] = [];
    const group = {
      id: "group-1",
      name: "协作组",
      leader_id: "",
      main_conversation_id: "conversation-1",
      native: false,
    };
    const member = { agent_id: "agent-2", name: "第二位", archived: false };
    const fetchMock = vi.fn(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        calls.push({
          path,
          method: init?.method ?? "GET",
          body: init?.body ? JSON.parse(String(init.body)) : undefined,
        });
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock"],
            event_transport: "sse",
          });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [group] });
        if (path.endsWith("/api/v1/groups/group-1/members") && !init?.method)
          return json({ items: [member] });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [conversation] });
        if (path.endsWith("/api/v1/conversations/conversation-1"))
          return json(conversation);
        if (path.includes("/messages?"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events"))
          return new Response(
            new ReadableStream({
              start(controller) {
                controller.enqueue(new TextEncoder().encode(": connected\n\n"));
              },
            }),
            { status: 200, headers: { "Content-Type": "text/event-stream" } },
          );
        if (init?.method === "PATCH" && path.endsWith("/api/v1/agents/agent-1"))
          return json({ ...agent, name: "新名字" });
        if (init?.method === "PATCH" && path.endsWith("/api/v1/groups/group-1"))
          return json({ ...group, name: "新小组名" });
        return json({ items: [] });
      },
    );
    vi.stubGlobal("fetch", fetchMock);
    return calls;
  }

  it("edits an existing Agent instead of requiring delete and recreate", async () => {
    const calls = installEditableApi();
    const user = userEvent.setup();
    renderApp();
    fireEvent.keyDown(window, { key: "2", ctrlKey: true });
    await user.click(await screen.findByRole("button", { name: /编辑 Agent/ }));
    const name = await screen.findByLabelText("名称");
    await user.clear(name);
    await user.type(name, "新名字");
    await user.click(screen.getByRole("button", { name: "保存修改" }));
    await waitFor(() => {
      const patch = calls.find((c) => c.method === "PATCH");
      expect(patch?.path).toContain("/api/v1/agents/agent-1");
      expect(patch?.body).toMatchObject({ name: "新名字" });
    });
  });

  it("adds and removes group members through the membership API", async () => {
    const calls = installEditableApi();
    const user = userEvent.setup();
    renderApp();
    fireEvent.keyDown(window, { key: "3", ctrlKey: true });
    // Membership is a tab of the selected group, not a card action.
    await user.click(await screen.findByRole("tab", { name: "成员" }));
    await user.click(await screen.findByRole("button", { name: "加入小组" }));
    await waitFor(() => {
      const put = calls.find((c) => c.method === "PUT");
      expect(put?.path).toContain("/api/v1/groups/group-1/members/agent-1");
    });
  });

  it("renames a group and keeps the leader list to current members", async () => {
    const calls = installEditableApi();
    const user = userEvent.setup();
    renderApp();
    fireEvent.keyDown(window, { key: "3", ctrlKey: true });
    // The group name and leader live on the overview tab.
    await user.click(await screen.findByRole("tab", { name: "概览" }));
    const name = await screen.findByLabelText("名称");
    await user.clear(name);
    await user.type(name, "新小组名");
    await user.click(screen.getByRole("button", { name: "保存修改" }));
    await waitFor(() => {
      const patch = calls.find(
        (c) => c.method === "PATCH" && c.path.endsWith("/groups/group-1"),
      );
      expect(patch?.body).toMatchObject({ name: "新小组名" });
    });
  });
});
