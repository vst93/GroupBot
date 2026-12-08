import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { App } from "./App";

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
const hit = {
  id: "message-9",
  conversation_id: "conversation-9",
  conversation_title: "调研记录",
  seq: 3,
  role: "assistant",
  content: "先做搜索再扩展",
  author_agent_id: agent.id,
  created_at: "2026-11-29T10:00:00Z",
};

function json(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

let sent: Array<Record<string, unknown>> = [];
let searches: string[] = [];

beforeEach(() => {
  sent = [];
  searches = [];
  history.replaceState(null, "", "/");
  localStorage.clear();
  localStorage.setItem("groupbot.owner-token", "valid-token");
  Object.defineProperty(navigator, "onLine", {
    configurable: true,
    value: true,
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      if (path.endsWith("/api/v1/status"))
        return json({
          version: "test",
          runtimes: ["mock"],
          event_transport: "sse",
        });
      if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
      if (path.endsWith("/api/v1/groups")) return json({ items: [] });
      if (path.endsWith("/api/v1/conversations/unread"))
        return json({ items: [], total: 0 });
      if (path.endsWith("/api/v1/conversations"))
        return json({ items: [conversation] });
      if (path.includes("/messages/search")) {
        searches.push(path);
        return json({ items: [hit], next_cursor: 0 });
      }
      if (path.includes("/messages?") && !path.includes("after=latest"))
        return json({ items: [], next_cursor: 0 });
      if (path.includes("/messages") && init?.method === "POST") {
        sent.push(JSON.parse(String(init.body)));
        return json({ message: { ...hit, id: "message-new" }, runs: [] }, 202);
      }
      if (path.includes("/events?after=latest"))
        return json({ items: [], next_cursor: 0 });
      if (path.includes("/events"))
        return new Response(new ReadableStream(), {
          status: 200,
          headers: { "Content-Type": "text/event-stream" },
        });
      return json({ items: [] });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("cross-conversation context", () => {
  it("sends ids from another conversation and never the text", async () => {
    render(<App />);
    await userEvent.click(
      await screen.findByRole("button", { name: /产品方向/ }),
    );
    await userEvent.click(screen.getByLabelText("引用其他会话"));
    // A short query must not hit the search endpoint at all.
    await userEvent.type(screen.getByLabelText("搜索引用片段"), "先");
    expect(await screen.findByText("输入至少 2 个字符")).toBeTruthy();
    expect(searches.length).toBe(0);
    await userEvent.type(screen.getByLabelText("搜索引用片段"), "搜索");
    const result = await screen.findByRole("button", { name: /调研记录/ });
    await userEvent.click(result);
    expect(await screen.findByText("其他会话")).toBeTruthy();
    await userEvent.type(screen.getByLabelText("撰写消息"), "结合这些");
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(sent.length).toBe(1));
    // Only the id pair is authoritative; the title is display-only and the
    // server re-reads the excerpt itself.
    expect(sent[0].context_refs).toEqual([
      {
        conversation_id: hit.conversation_id,
        message_id: hit.id,
        conversation_title: hit.conversation_title,
      },
    ]);
    expect(JSON.stringify(sent[0])).not.toContain(hit.content);
    // The chip clears after a successful send.
    await waitFor(() => expect(screen.queryByText("其他会话")).toBeNull());
  });

  it("lets a picked reference be removed before sending", async () => {
    render(<App />);
    await userEvent.click(
      await screen.findByRole("button", { name: /产品方向/ }),
    );
    await userEvent.click(screen.getByLabelText("引用其他会话"));
    await userEvent.type(screen.getByLabelText("搜索引用片段"), "搜索");
    await userEvent.click(
      await screen.findByRole("button", { name: /调研记录/ }),
    );
    expect(await screen.findByText("其他会话")).toBeTruthy();
    await userEvent.click(screen.getByLabelText("移除引用片段"));
    await waitFor(() => expect(screen.queryByText("其他会话")).toBeNull());
    await userEvent.type(screen.getByLabelText("撰写消息"), "不引用");
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(sent.length).toBe(1));
    expect(sent[0].context_refs).toEqual([]);
  });
});
