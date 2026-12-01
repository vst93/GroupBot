import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  render,
  screen,
  waitFor,
  fireEvent,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { App } from "./App";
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

afterEach(() => cleanup());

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
  it("loads a conversation and renders durable history and workspace navigation", async () => {
    installApi();
    render(<App />);
    expect(await screen.findByText("先确认目标")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "研究伙伴" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Agent1/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /小组0/ })).toBeInTheDocument();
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
    render(<App />);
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

  it("creates a Codex Agent with the selected Codex model", async () => {
    const fetchMock = installApi();
    const codexModel = {
      id: "codex-test",
      runtime: "codex",
      provider: "codex-cli",
      name: "Codex test",
      model: "model-test",
      configured: true,
      api: "",
    };
    let submitted: Record<string, unknown> | undefined;
    fetchMock.mockImplementation(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        if (path.endsWith("/api/v1/agents") && init?.method === "POST") {
          submitted = JSON.parse(String(init.body)) as Record<string, unknown>;
          return json(
            {
              ...agent,
              id: "codex-agent",
              name: "Codex teammate",
              runtime: "codex",
              model_id: "codex-test",
            },
            201,
          );
        }
        if (path.endsWith("/api/v1/status"))
          return json({ version: "test", runtimes: ["mock", "codex"] });
        if (path.endsWith("/api/v1/models"))
          return json({ items: [codexModel] });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [] });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [conversation] });
        if (path.endsWith("/messages?before=latest&limit=200"))
          return json({ items: [message], next_cursor: 1 });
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
        return json({ items: [] });
      },
    );
    const user = userEvent.setup();
    render(<App />);
    await screen.findByText("先确认目标");
    await user.click(screen.getByRole("button", { name: /Agent1/ }));
    await user.click(await screen.findByRole("button", { name: /创建 Agent/ }));
    const dialog = await screen.findByRole("dialog");
    await user.type(
      within(dialog).getByLabelText("Agent 名称"),
      "Codex teammate",
    );
    await user.selectOptions(within(dialog).getByLabelText("运行时"), "codex");
    await user.click(within(dialog).getByRole("button", { name: /创建/ }));
    await waitFor(() =>
      expect(submitted).toEqual({
        name: "Codex teammate",
        runtime: "codex",
        model_id: "codex-test",
      }),
    );
  });

  it("opens task, five-scope memory, and service settings from keyboard navigation", async () => {
    installApi();
    render(<App />);
    await screen.findByText("先确认目标");
    fireEvent.keyDown(window, { key: "4", ctrlKey: true });
    expect(
      await screen.findByRole("heading", { name: "小组任务" }),
    ).toBeInTheDocument();
    expect(screen.getByText("需要先创建小组")).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "5", ctrlKey: true });
    expect(
      await screen.findByRole("heading", { name: "五作用域记忆" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "成员" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "会话" })).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "6", ctrlKey: true });
    expect(
      await screen.findByRole("heading", { name: "目标与运行控制" }),
    ).toBeInTheDocument();
    expect(screen.getByText(/审批记录本身不会执行动作/)).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "7", ctrlKey: true });
    expect(
      await screen.findByRole("heading", { name: "服务状态" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "模型与 Runtime" }),
    ).toBeInTheDocument();
  });

  it("disables sending while offline and keeps the draft text intact", async () => {
    const fetchMock = installApi();
    render(<App />);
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
