import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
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
const other = { ...conversation, id: "conversation-2", title: "另一个会话" };

function json(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  history.replaceState(null, "", "/");
  localStorage.clear();
  localStorage.setItem("groupbot.owner-token", "valid-token");
  Object.defineProperty(navigator, "onLine", {
    configurable: true,
    value: true,
  });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("unread badges", () => {
  it("shows a server count and clears only after the server confirms", async () => {
    const marks: string[] = [];
    let unread = [
      {
        conversation_id: conversation.id,
        last_read_seq: 0,
        unread: 3,
        latest_seq: 4,
      },
      { conversation_id: other.id, last_read_seq: 0, unread: 0, latest_seq: 1 },
    ];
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
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({
            items: unread,
            total: unread.reduce((s, i) => s + i.unread, 0),
          });
        if (path.includes("/read")) {
          marks.push(path);
          const id = path.split("/")[4];
          unread = unread.map((item) =>
            item.conversation_id === id
              ? { ...item, unread: 0, last_read_seq: item.latest_seq }
              : item,
          );
          return json({
            conversation_id: id,
            last_read_seq: 4,
            unread: 0,
            latest_seq: 4,
          });
        }
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [] });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [conversation, other] });
        if (path.includes("/messages?"))
          return json({ items: [], next_cursor: 0 });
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
    render(<App />);
    // The badge comes from the server count, not from client-side inference.
    // Both the rail and the sidebar carry a badge, so scope to the sidebar item.
    const item = (
      await screen.findByRole("button", { name: /产品方向/ })
    ).closest("button")!;
    expect(await within(item).findByLabelText("3 条未读")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: /产品方向/ }));
    await waitFor(() =>
      expect(marks.some((path) => path.includes(conversation.id))).toBe(true),
    );
    // Only the opened conversation is marked, and the badge disappears.
    expect(marks.every((path) => path.includes(conversation.id))).toBe(true);
    await waitFor(() =>
      expect(within(item).queryByLabelText("3 条未读")).toBeNull(),
    );
  });

  it("keeps the badge when the server does not confirm", async () => {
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
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({
            items: [
              {
                conversation_id: conversation.id,
                last_read_seq: 0,
                unread: 2,
                latest_seq: 3,
              },
            ],
            total: 2,
          });
        if (path.includes("/read")) return json({ error: { code: "x" } }, 500);
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [] });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [conversation] });
        if (path.includes("/messages?"))
          return json({ items: [], next_cursor: 0 });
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
    render(<App />);
    const item = (
      await screen.findByRole("button", { name: /产品方向/ })
    ).closest("button")!;
    expect(await within(item).findByLabelText("2 条未读")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: /产品方向/ }));
    // A failed mark must not optimistically clear the badge.
    await new Promise((resolve) => window.setTimeout(resolve, 50));
    expect(within(item).getByLabelText("2 条未读")).toBeTruthy();
  });
});
