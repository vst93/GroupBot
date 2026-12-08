import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IMBindings } from "./IMBindings";
import { PreferencesProvider } from "../lib/prefs";

// The card reads its copy from the preference context; the default locale is
// Chinese, so the existing assertions still describe the zh UI.
function renderBindings(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const group = {
  id: "g1",
  name: "工程组",
  leader_id: "a1",
  main_conversation_id: "c1",
  native: true,
};

const binding = {
  id: "b1",
  platform: "telegram",
  group_id: group.id,
  chat_id: "-1001234567890",
  status: "active" as const,
  revision: 1,
  created_at: "2026-12-02T00:00:00Z",
  updated_at: "2026-12-02T00:00:00Z",
};

describe("IMBindings", () => {
  it("binds a second platform and shows the per-platform webhook path", async () => {
    const posts: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        if (init?.method === "POST") {
          posts.push(`${path} ${String(init.body)}`);
          return Response.json({ ...binding }, { status: 201 });
        }
        return Response.json({ items: [] });
      }),
    );
    renderBindings(<IMBindings group={group} onError={vi.fn()} />);
    // The webhook path is shown so the Owner knows what to configure upstream.
    expect(
      await screen.findByText(/\/api\/v1\/integrations\/im\/feishu\/webhook/),
    ).toBeTruthy();
    await userEvent.selectOptions(screen.getByLabelText("平台"), "telegram");
    await userEvent.type(screen.getByLabelText("会话 ID"), "-1001234567890");
    await userEvent.click(screen.getByRole("button", { name: "绑定" }));
    await waitFor(() => expect(posts.length).toBe(1));
    expect(posts[0]).toContain('"platform":"telegram"');
    expect(posts[0]).toContain('"chat_id":"-1001234567890"');
  });

  it("revokes with the current revision only after confirmation", async () => {
    const calls: { method: string; body: string }[] = [];
    const confirm = vi.fn(() => true);
    vi.stubGlobal("confirm", confirm);
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "POST") {
          calls.push({ method: "POST", body: String(init.body) });
          return Response.json({ ...binding, status: "revoked", revision: 2 });
        }
        return Response.json({ items: [binding] });
      }),
    );
    renderBindings(<IMBindings group={group} onError={vi.fn()} />);
    await userEvent.click(await screen.findByRole("button", { name: "撤销" }));
    expect(confirm).toHaveBeenCalled();
    await waitFor(() => expect(calls.length).toBe(1));
    // The revision travels with the revoke so a stale tab cannot win.
    expect(calls[0].body).toContain('"expected_revision":1');
  });

  it("does not revoke when the confirmation is declined", async () => {
    vi.stubGlobal(
      "confirm",
      vi.fn(() => false),
    );
    const fetchMock = vi.fn(
      async (_input: RequestInfo | URL, _init?: RequestInit) =>
        Response.json({ items: [binding] }),
    );
    vi.stubGlobal("fetch", fetchMock);
    renderBindings(<IMBindings group={group} onError={vi.fn()} />);
    await userEvent.click(await screen.findByRole("button", { name: "撤销" }));
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === "POST"),
    ).toBe(false);
  });
});
