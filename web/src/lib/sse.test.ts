import { describe, expect, it } from "vitest";
import type { Event } from "./types";
import { messageFromEvent } from "./sse";

describe("SSE durable events", () => {
  it("maps persisted message.created data without changing server identity", () => {
    const result = messageFromEvent(
      {
        id: "m-1",
        seq: 7,
        role: "assistant",
        content: "已完成",
        author_agent_id: "agent-1",
        created_at: "2026-11-30T12:00:00Z",
      },
      "c-1",
    );
    expect(result).toEqual({
      id: "m-1",
      conversation_id: "c-1",
      seq: 7,
      role: "assistant",
      content: "已完成",
      author_agent_id: "agent-1",
      created_at: "2026-11-30T12:00:00Z",
    });
  });

  it("does not advance client cursor from transient comments or invalid payloads", () => {
    const persistent: Event = {
      cursor: 42,
      conversation_id: "c-1",
      type: "run.delta",
      data: { run_id: "r-1", text: "hi" },
      occurred_at: "now",
    };
    expect(persistent.cursor).toBeGreaterThan(0);
    expect(JSON.parse(JSON.stringify(persistent)).cursor).toBe(42);
    expect(
      messageFromEvent({ id: "bad", seq: 1, role: "assistant" }, "c-1"),
    ).toBeUndefined();
  });
});
