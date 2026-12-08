import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { GroupKnowledge } from "./GroupKnowledge";
import { UsageOverview } from "./UsageOverview";
import { PreferencesProvider } from "../lib/prefs";

// The panel reads its copy from the preference context; the default locale is
// Chinese, so the existing assertions still describe the zh UI.
function renderKnowledge(ui: React.ReactElement) {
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

describe("GroupKnowledge", () => {
  it("surfaces a pending checkpoint with approve and reject actions", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        calls.push(`${init?.method ?? "GET"} ${path}`);
        if (path.includes("/checkpoint/history"))
          return Response.json({ items: [] });
        if (path.endsWith("/checkpoint"))
          return Response.json({
            id: "cp1",
            group_id: group.id,
            revision: 2,
            status: "candidate",
            objective: "完成登录改造",
            constraints: ["不改动数据库"],
            artifact_refs: [],
            open_questions: ["灰度比例？"],
            source_run_id: "r1",
            author_agent_id: "a1",
            created_at: "2026-12-02T00:00:00Z",
            updated_at: "2026-12-02T00:00:00Z",
          });
        if (path.endsWith("/blackboard"))
          return Response.json({
            items: [
              {
                id: "b1",
                group_id: group.id,
                key: "接口约定",
                value: "统一用 v2",
                revision: 1,
                status: "active",
                source_run_id: "",
                author_agent_id: "",
                created_at: "",
                updated_at: "",
              },
            ],
          });
        if (path.endsWith("/charter"))
          return Response.json({
            group_id: group.id,
            owner_id: "owner",
            revision: 3,
            decision_rules: ["先讨论再改"],
            quality_requirements: [],
            budget_policy: "",
            boundaries: [],
            updated_by: "",
            created_at: "",
            updated_at: "",
          });
        return Response.json({});
      }),
    );
    renderKnowledge(<GroupKnowledge group={group} onError={vi.fn()} />);
    expect(await screen.findByText("完成登录改造")).toBeTruthy();
    expect(screen.getByText("待审核")).toBeTruthy();
    expect(screen.getByText("灰度比例？")).toBeTruthy();
    // The blackboard and charter used to have no entry point at all.
    expect(screen.getByText("接口约定")).toBeTruthy();
    expect(screen.getByDisplayValue("先讨论再改")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: /采纳/ }));
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.startsWith("POST") && call.includes("/checkpoints/cp1/review"),
        ),
      ).toBe(true),
    );
  });
});

describe("UsageOverview", () => {
  it("shows unknown cost as unknown, never as zero", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        Response.json({
          days: 30,
          since: "2026-11-09T00:00:00Z",
          total: {
            key: "total",
            label: "全部",
            runs: 3,
            input_tokens: 1200,
            output_tokens: 300,
            cached_input_tokens: null,
            cost_usd: null,
            unknown_runs: 3,
          },
          by_day: [],
          by_agent: [
            {
              key: "a1",
              label: "研究伙伴",
              runs: 3,
              input_tokens: 1200,
              output_tokens: 300,
              cached_input_tokens: null,
              cost_usd: null,
              unknown_runs: 3,
            },
          ],
          by_model: [],
          native_runs: 3,
          unknown_runs: 3,
        }),
      ),
    );
    // UsageOverview reads its labels from the preference context.
    render(
      <PreferencesProvider>
        <UsageOverview onError={vi.fn()} />
      </PreferencesProvider>,
    );
    expect(await screen.findByText("研究伙伴")).toBeTruthy();
    // Every cost cell must read 未知; rendering 0 would corrupt budget trust.
    expect(screen.getAllByText("未知").length).toBeGreaterThan(0);
    expect(screen.queryByText("$0.0000")).toBeNull();
  });
});
