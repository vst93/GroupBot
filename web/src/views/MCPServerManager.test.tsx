import { afterEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MCPServerManager } from "./MCPServerManager";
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
      <MCPServerManager onError={onError} />
    </PreferencesProvider>,
  );
}

const server = {
  id: "m1",
  name: "docs",
  transport: "http" as const,
  target: "https://example.com/mcp",
  args: [],
  headers: { Authorization: "Bearer ${DOCS_TOKEN}" },
  description: "Product documentation",
  enabled: true,
  revision: 1,
  created_at: "2026-12-02T00:00:00Z",
  updated_at: "2026-12-02T00:00:00Z",
};

describe("MCPServerManager", () => {
  it("registers a server with an ${ENV} auth reference", async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        calls.push(`${init?.method ?? "GET"} ${path}`);
        if (path.endsWith("/api/v1/mcp-servers") && init?.method === "POST") {
          calls.push(String(init.body));
          return Response.json(server, { status: 201 });
        }
        if (path.endsWith("/api/v1/mcp-servers"))
          return Response.json({ items: [] });
        return Response.json({});
      }),
    );
    renderManager();
    await userEvent.click(
      await screen.findByRole("button", { name: /登记 MCP 服务/ }),
    );
    await userEvent.type(screen.getByLabelText(/名称/), "docs");
    await userEvent.type(
      screen.getByLabelText("服务 URL"),
      "https://example.com/mcp",
    );
    // userEvent.type treats { } as key descriptors, so a template reference
    // must be set as a plain value change.
    fireEvent.change(screen.getByLabelText(/Authorization/), {
      target: { value: "Bearer ${DOCS_TOKEN}" },
    });
    await userEvent.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() =>
      expect(calls.some((call) => call.includes('"name":"docs"'))).toBe(true),
    );
    const posted = calls.find((call) => call.includes('"name":"docs"'))!;
    // The header keeps the reference; the UI never sends a literal token.
    expect(posted).toContain("${DOCS_TOKEN}");
    expect(posted).toContain('"transport":"http"');
  });

  it("toggles with the current revision and shows the enabled state", async () => {
    const calls: { method: string; path: string; body: string }[] = [];
    let enabled = true;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = String(input);
        const method = init?.method ?? "GET";
        calls.push({ method, path, body: String(init?.body ?? "") });
        if (method === "PATCH") {
          enabled = false;
          return Response.json({ ...server, enabled: false, revision: 2 });
        }
        return Response.json({ items: [{ ...server, enabled }] });
      }),
    );
    renderManager();
    expect(await screen.findByText("已启用")).toBeTruthy();
    await userEvent.click(screen.getByRole("checkbox"));
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.method === "PATCH" &&
            call.body.includes('"expected_revision":1'),
        ),
      ).toBe(true),
    );
    expect(await screen.findByText("已停用")).toBeTruthy();
  });

  it("requires confirmation before deleting", async () => {
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    const fetchMock = vi.fn(
      async (_input: RequestInfo | URL, init?: RequestInit) => {
        const method = init?.method ?? "GET";
        if (method === "DELETE") return new Response(null, { status: 204 });
        return Response.json({ items: [server] });
      },
    );
    vi.stubGlobal("fetch", fetchMock);
    renderManager();
    await userEvent.click(
      await screen.findByRole("button", { name: "删除 docs" }),
    );
    expect(confirm).toHaveBeenCalled();
    // A declined confirmation must not delete.
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === "DELETE"),
    ).toBe(false);
  });
});
