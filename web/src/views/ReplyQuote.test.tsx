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
const original = {
  id: "message-1",
  conversation_id: conversation.id,
  seq: 1,
  role: "assistant",
  content: "我们决定用 SQLite",
  author_agent_id: agent.id,
  created_at: "2026-11-30T12:00:00Z",
};

function json(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

let sent: Array<Record<string, unknown>> = [];

beforeEach(() => {
  sent = [];
  history.replaceState(null, "", "/");
  localStorage.clear();
  localStorage.setItem("groupbot.owner-token", "valid-token");
  Object.defineProperty(navigator, "onLine", {
    configurable: true,
    value: true,
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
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
      if (path.includes("/messages?") && !path.includes("after=latest"))
        return json({ items: [original], next_cursor: 0 });
      if (path.includes("/messages") && _init?.method === "POST") {
        sent.push(JSON.parse(String(_init.body)));
        return json(
          { message: { ...original, id: "message-2" }, runs: [] },
          202,
        );
      }
      if (path.includes("/events?after=latest"))
        return json({ items: [], next_cursor: 0 });
      if (path.includes("/events"))
        return new Response(new ReadableStream(), {
          status: 200,
          headers: { "Content-Type": "text/event-stream" },
        });
      if (String(_init?.method || "GET").toUpperCase() === "POST")
        return json(
          { message: { ...original, id: "message-2" }, runs: [] },
          202,
        );
      return json({ items: [] });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("reply quoting", () => {
  it("sends the quoted message id and shows the quote in the composer", async () => {
    render(<App />);
    await userEvent.click(
      await screen.findByRole("button", { name: /产品方向/ }),
    );
    // The quote control appears on each message.
    const reply = await screen.findByRole("button", { name: "引用" });
    await userEvent.click(reply);
    expect(await screen.findByText("回复 Agent")).toBeTruthy();
    const box = screen.getByLabelText("撰写消息");
    await userEvent.type(box, "为什么这么决定");
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(sent.length).toBe(1));
    // The wire payload names the quoted message, not its text.
    expect(sent[0].reply_to).toBe(original.id);
    expect(String(sent[0].content)).toBe("为什么这么决定");
    // The preview clears after a successful send.
    await waitFor(() => expect(screen.queryByText("回复 Agent")).toBeNull());
  });

  it("drops the quote when cancelled so it cannot leak into the next message", async () => {
    render(<App />);
    await userEvent.click(
      await screen.findByRole("button", { name: /产品方向/ }),
    );
    await userEvent.click(await screen.findByRole("button", { name: "引用" }));
    expect(await screen.findByText("回复 Agent")).toBeTruthy();
    await userEvent.click(screen.getByLabelText("取消引用"));
    await waitFor(() => expect(screen.queryByText("回复 Agent")).toBeNull());
    await userEvent.type(screen.getByLabelText("撰写消息"), "普通消息");
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(sent.length).toBe(1));
    // An ordinary message must not carry a stale quote.
    expect(sent[0].reply_to).toBe("");
  });
});
