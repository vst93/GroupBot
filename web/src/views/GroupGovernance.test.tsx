import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { GroupGovernance } from "./GroupGovernance";
import { PreferencesProvider } from "../lib/prefs";

// The panel reads its copy from the preference context; the default locale is
// Chinese, so the existing assertions still describe the zh UI.
function renderGovernance(ui: React.ReactElement) {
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

describe("GroupGovernance", () => {
  it("lets the Owner decide an open proposal and toggle reflection", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        calls.push(
          `${init?.method ?? "GET"} ${path}${init?.body ? " " + String(init.body) : ""}`,
        );
        if (path.includes("/proposals"))
          return Response.json({
            items: [
              {
                id: "p1",
                owner_id: "owner",
                group_id: group.id,
                title: "改用灰度发布",
                body: "先 5% 再全量",
                status: "open",
                revision: 1,
                decision: "",
                decision_basis: "",
                source_run_id: "",
                author_agent_id: "",
                expires_at: "",
                created_at: "",
                updated_at: "",
              },
            ],
          });
        if (path.includes("/reflections")) return Response.json({ items: [] });
        if (path.endsWith("/reflection-control"))
          return Response.json({
            group_id: group.id,
            enabled: false,
            daily_run_limit: 3,
            revision: 1,
            updated_at: "",
          });
        if (path.includes("/capabilities")) return Response.json({ items: [] });
        return Response.json({});
      }),
    );
    renderGovernance(<GroupGovernance group={group} onError={vi.fn()} />);
    expect(await screen.findByText("改用灰度发布")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: /采纳/ }));
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.startsWith("PATCH") &&
            call.includes("/proposals/p1") &&
            call.includes("accepted"),
        ),
      ).toBe(true),
    );
    // Reflection is off by default and only turns on with an explicit toggle.
    await userEvent.click(screen.getByRole("checkbox"));
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.startsWith("PATCH") &&
            call.includes("/reflection-control") &&
            call.includes('"enabled":true'),
        ),
      ).toBe(true),
    );
  });
});
