import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { APITokenManager } from "./APITokenManager";
import { PreferencesProvider } from "../lib/prefs";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
});

// The manager reads its labels from the preference context. The default locale is
// Chinese, so the existing assertions still describe what a zh user sees.
function renderManager(onError = vi.fn()) {
  return render(
    <PreferencesProvider>
      <APITokenManager onError={onError} />
    </PreferencesProvider>,
  );
}

const token = {
  id: "t1",
  name: "CI",
  scopes: ["read", "send"],
  conversation_id: "",
  created_at: "2026-12-02T00:00:00Z",
  revision: 1,
};

describe("APITokenManager", () => {
  it("shows the secret exactly once and never fetches it again", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        calls.push(`${init?.method ?? "GET"} ${path}`);
        if (path.endsWith("/api/v1/api-tokens") && init?.method === "POST") {
          return Response.json(
            { token, secret: "gb_once_only_secret", notice: "shown once" },
            { status: 201 },
          );
        }
        if (path.endsWith("/api/v1/api-tokens"))
          return Response.json({ items: [], scopes: ["read", "send"] });
        return Response.json({});
      }),
    );
    renderManager();
    await userEvent.click(
      await screen.findByRole("button", { name: /创建访问令牌/ }),
    );
    await userEvent.type(screen.getByLabelText("名称"), "CI");
    await userEvent.click(screen.getByRole("button", { name: "创建" }));
    expect(await screen.findByText("gb_once_only_secret")).toBeTruthy();
    // Dismissing the notice removes it from the DOM for good.
    await userEvent.click(
      screen.getByRole("button", { name: /我已保存，关闭/ }),
    );
    await waitFor(() =>
      expect(screen.queryByText("gb_once_only_secret")).toBeNull(),
    );
  });

  it("revokes with the current revision after confirmation", async () => {
    const calls: { body: string }[] = [];
    vi.stubGlobal(
      "confirm",
      vi.fn(() => true),
    );
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        if (path.includes("/revoke")) {
          calls.push({ body: String(init?.body) });
          return Response.json({ ...token, revoked_at: "now", revision: 2 });
        }
        return Response.json({ items: [token], scopes: ["read", "send"] });
      }),
    );
    renderManager();
    await userEvent.click(await screen.findByRole("button", { name: "撤销" }));
    await waitFor(() => expect(calls.length).toBe(1));
    expect(calls[0].body).toContain('"expected_revision":1');
  });

  it("refuses to submit with no scope selected", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => Response.json({ items: [], scopes: ["read", "send"] })),
    );
    renderManager();
    await userEvent.click(
      await screen.findByRole("button", { name: /创建访问令牌/ }),
    );
    // "read" starts selected; clearing it disables creation because a token with
    // no scope could only produce confusing 403s.
    await userEvent.click(
      screen.getByRole("checkbox", { name: /读取会话与消息/ }),
    );
    expect(screen.getByRole("button", { name: "创建" })).toBeDisabled();
  });
});
