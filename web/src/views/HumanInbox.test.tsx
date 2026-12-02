import { afterEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { HumanInbox } from "./HumanInbox";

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
    render(<HumanInbox onError={vi.fn()} onOpenItem={onOpenItem} />);

    expect(await screen.findByText("Paused release goal")).toBeTruthy();
    expect(screen.getByText("Inbox group · paused")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /查看目标/ }));
    expect(onOpenItem).toHaveBeenCalledWith(
      expect.objectContaining({ kind: "goal", group_id: "group-1" }),
    );
  });

  it("shows an empty state when no action is pending", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => Response.json({ items: [] })),
    );
    render(<HumanInbox onError={vi.fn()} onOpenItem={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByText("暂时没有待处理事项")).toBeTruthy(),
    );
    expect(screen.getByText(/不会在空闲时制造模型调用/)).toBeTruthy();
  });
});
