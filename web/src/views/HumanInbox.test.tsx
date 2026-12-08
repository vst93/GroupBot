import { afterEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { HumanInbox } from "./HumanInbox";
import { PreferencesProvider } from "../lib/prefs";

// The inbox reads its labels from the preference context; the default locale is
// Chinese, so the existing assertions still describe the zh UI.
function renderInbox(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("HumanInbox", () => {
  it("renders owner action items and navigates paused goals to goal management", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        Response.json({
          items: [
            {
              kind: "goal",
              id: "goal-1",
              group_id: "group-1",
              group_name: "Inbox group",
              conversation_id: "conversation-1",
              title: "Paused release goal",
              status: "paused",
              occurred_at: "2026-12-02T10:00:00Z",
            },
          ],
        }),
      ),
    );
    const onOpenItem = vi.fn();
    renderInbox(<HumanInbox onError={vi.fn()} onOpenItem={onOpenItem} />);

    expect(await screen.findByText("Paused release goal")).toBeTruthy();
    expect(screen.getByText("Inbox group · paused")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /查看目标/ }));
    expect(onOpenItem).toHaveBeenCalledWith(
      expect.objectContaining({ kind: "goal", group_id: "group-1" }),
    );
  });

  it("offers safe task reset and expired lease reconciliation actions", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        Response.json({
          items: [
            {
              kind: "task",
              id: "task-1",
              group_id: "group-1",
              group_name: "Inbox group",
              conversation_id: "conversation-1",
              title: "Interrupted task",
              status: "needs_review",
              occurred_at: "2026-12-02T10:00:00Z",
            },
            {
              kind: "job",
              id: "job-1",
              group_id: "group-1",
              group_name: "Inbox group",
              conversation_id: "conversation-1",
              title: "Scheduled work requires reconciliation",
              status: "interrupted",
              error_code: "lease_expired",
              fence: 3,
              occurred_at: "2026-12-02T09:00:00Z",
            },
          ],
        }),
      )
      .mockResolvedValueOnce(Response.json({ id: "task-1" }))
      .mockResolvedValueOnce(
        Response.json({
          items: [
            {
              kind: "job",
              id: "job-1",
              group_id: "group-1",
              group_name: "Inbox group",
              conversation_id: "conversation-1",
              title: "Scheduled work requires reconciliation",
              status: "interrupted",
              error_code: "lease_expired",
              fence: 3,
              occurred_at: "2026-12-02T09:00:00Z",
            },
          ],
        }),
      )
      .mockResolvedValueOnce(Response.json({ id: "job-1" }))
      .mockResolvedValueOnce(Response.json({ items: [] }));
    vi.stubGlobal("fetch", fetchMock);
    vi.stubGlobal(
      "confirm",
      vi.fn(() => true),
    );
    renderInbox(<HumanInbox onError={vi.fn()} onOpenItem={vi.fn()} />);

    expect(await screen.findByText("Interrupted task")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /重置/ }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/tasks/task-1/resolve",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ action: "reset" }),
        }),
      ),
    );
    expect(
      await screen.findByText("Scheduled work requires reconciliation"),
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /核对并恢复/ }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/jobs/job-1/resolve",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ action: "reconcile", expected_fence: 3 }),
        }),
      ),
    );
  });

  it("surfaces an Agent-proposed memory for Owner review", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        Response.json({
          items: [
            {
              kind: "memory",
              id: "memory-1",
              group_id: "",
              group_name: "记忆候选",
              conversation_id: "",
              title: "用户希望被称为 v",
              status: "candidate",
              scope: "agent",
              scope_id: "agent-1",
              occurred_at: "2026-12-02T10:00:00Z",
            },
          ],
        }),
      ),
    );
    const onOpenItem = vi.fn();
    renderInbox(<HumanInbox onError={vi.fn()} onOpenItem={onOpenItem} />);
    expect(await screen.findByText("用户希望被称为 v")).toBeTruthy();
    expect(screen.getByText("记忆候选 · 待你确认")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /审核记忆/ }));
    expect(onOpenItem).toHaveBeenCalledWith(
      expect.objectContaining({ kind: "memory", scope: "agent" }),
    );
  });

  it("shows an empty state when no action is pending", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => Response.json({ items: [] })),
    );
    renderInbox(<HumanInbox onError={vi.fn()} onOpenItem={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByText("暂时没有待处理事项")).toBeTruthy(),
    );
    expect(screen.getByText(/不会在空闲时制造模型调用/)).toBeTruthy();
  });
});
