import { afterEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { GoalRunPolicy } from "./GoalRunPolicy";
import { PreferencesProvider } from "../lib/prefs";

const budget = {
  goal_id: "goal-1",
  daily_run_limit: null,
  daily_cost_limit_usd: 2,
  runs_used_today: 1,
  runs_reserved: 1,
  cost_used_today_usd: null,
  cost_usage_unknown: true,
  revision: 2,
  updated_at: "2026-12-02T00:00:00Z",
};
const loop = {
  goal_id: "goal-1",
  failure_limit: 3,
  base_backoff_seconds: 30,
  max_backoff_seconds: 600,
  no_progress_seconds: 0,
  failure_count: 1,
  next_dispatch_at: "2026-12-02T00:01:00Z",
  last_progress_at: "2026-12-02T00:00:00Z",
  pause_reason: "",
  revision: 4,
  updated_at: "2026-12-02T00:00:00Z",
};

// The component reads its copy from the preference context. The default locale is
// Chinese, so the existing assertions still describe the zh UI.
function renderWithPrefs(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("GoalRunPolicy", () => {
  it("shows unknown spend and reservation state, then saves revision-bound budget and supervision policies", async () => {
    const requests: Array<{ path: string; method: string; body: unknown }> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        const method = init?.method ?? "GET";
        const body = init?.body ? JSON.parse(String(init.body)) : undefined;
        requests.push({ path, method, body });
        if (path.endsWith("/budget") && method === "GET")
          return Response.json(budget);
        if (path.endsWith("/loop") && method === "GET")
          return Response.json(loop);
        if (path.endsWith("/budget") && method === "PATCH")
          return Response.json({ ...budget, daily_run_limit: 5, revision: 3 });
        if (path.endsWith("/loop") && method === "PATCH")
          return Response.json({
            ...loop,
            no_progress_seconds: 3600,
            revision: 5,
          });
        return Response.json(
          { error: { code: "not_found", message: "not found" } },
          { status: 404 },
        );
      }),
    );
    renderWithPrefs(<GoalRunPolicy goalId="goal-1" onError={vi.fn()} />);

    expect(await screen.findByText(/存在未知用量/)).toBeTruthy();
    expect(screen.getByText(/租约预留 1 次/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText("调度运行上限"), {
      target: { value: "5" },
    });
    fireEvent.click(screen.getByRole("button", { name: "保存预算" }));
    await waitFor(() =>
      expect(
        requests.some(
          (request) =>
            request.method === "PATCH" && request.path.endsWith("/budget"),
        ),
      ).toBe(true),
    );
    expect(
      requests.find(
        (request) =>
          request.method === "PATCH" && request.path.endsWith("/budget"),
      )?.body,
    ).toEqual({
      expected_revision: 2,
      daily_run_limit: 5,
      daily_cost_limit_usd: 2,
    });

    fireEvent.change(screen.getByLabelText("无进展自动暂停（秒；0 关闭）"), {
      target: { value: "3600" },
    });
    fireEvent.click(screen.getByRole("button", { name: "保存监督策略" }));
    await waitFor(() =>
      expect(
        requests.some(
          (request) =>
            request.method === "PATCH" && request.path.endsWith("/loop"),
        ),
      ).toBe(true),
    );
    expect(
      requests.find(
        (request) =>
          request.method === "PATCH" && request.path.endsWith("/loop"),
      )?.body,
    ).toEqual({
      expected_revision: 4,
      failure_limit: 3,
      base_backoff_seconds: 30,
      max_backoff_seconds: 600,
      no_progress_seconds: 3600,
    });
  });
});
