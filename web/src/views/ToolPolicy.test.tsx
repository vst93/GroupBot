import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ToolPolicyCard } from "./ToolPolicy";
import { PreferencesProvider } from "../lib/prefs";

const json = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json" },
  });

// The card reads its copy from the preference context; the default locale is
// Chinese, so the existing assertions still describe the zh UI.
function renderCard(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});
beforeEach(() => {
  localStorage.setItem("groupbot.owner-token", "fixture-token");
});

describe("ToolPolicyCard", () => {
  // A group has no Agent to name, so the revision lookup must accept an empty
  // Agent. It used to fail with "not found", which left the checkbox stuck.
  it("loads and toggles a group policy without an Agent identifier", async () => {
    const calls: { method: string; body: unknown }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        calls.push({
          method: init?.method ?? "GET",
          body: init?.body ? JSON.parse(String(init.body)) : undefined,
        });
        if (init?.method === "PATCH")
          return json({
            group_allow_tools: true,
            revision: 1,
            is_sandbox: false,
          });
        return json({
          group_allow_tools: false,
          revision: 0,
          is_sandbox: false,
        });
      }),
    );
    const user = userEvent.setup();
    renderCard(<ToolPolicyCard kind="group" id="g1" name="工程组" />);
    const toggle = await screen.findByRole("checkbox", {
      name: /允许本小组成员执行工具/,
    });
    expect(toggle).not.toBeChecked();
    expect(toggle).toBeEnabled();
    await user.click(toggle);
    await waitFor(() => expect(toggle).toBeChecked());
    const patch = calls.find((c) => c.method === "PATCH");
    expect(patch?.body).toEqual({ allow_tools: true, expected_revision: 0 });
  });

  it("surfaces the server rejection instead of silently staying unchecked", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "PATCH")
          return json(
            { error: { code: "conflict", message: "conflict" } },
            409,
          );
        return json({
          group_allow_tools: false,
          revision: 0,
          is_sandbox: false,
        });
      }),
    );
    const user = userEvent.setup();
    renderCard(<ToolPolicyCard kind="group" id="g1" name="工程组" />);
    const toggle = await screen.findByRole("checkbox");
    await user.click(toggle);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /配置或状态已变化/,
    );
    expect(toggle).not.toBeChecked();
  });

  it("keeps the Agent wording and revision separate from groups", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        json({ agent_allow_tools: true, revision: 3, is_sandbox: false }),
      ),
    );
    renderCard(<ToolPolicyCard kind="agent" id="a1" name="原生甲" />);
    const toggle = await screen.findByRole("checkbox", {
      name: /允许该 Agent 执行工具/,
    });
    await waitFor(() => expect(toggle).toBeChecked());
  });
});
