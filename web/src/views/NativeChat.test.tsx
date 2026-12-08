import { afterEach, beforeEach, expect, it, vi } from "vitest";
import {
  cleanup,
  render,
  screen,
  fireEvent,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ProfileManager, NativeSessionStatus } from "./NativeChat";
import { PreferencesProvider } from "../lib/prefs";
import { NativeHistoryPanel } from "./NativeHistoryPanel";
import { renderApp } from "./testRender";
import type { NativeProfile, NativeSession } from "../lib/types";

const profile: NativeProfile = {
  id: "profile-1",
  generation: 1,
  name: "开发 Pi",
  binary_path: "/usr/bin/pi",
  cwd: "/work",
  agent_dir: "",
  trust_mode: "personal_trusted_local",
  max_run_seconds: 120,
  inherit_extensions: false,
  skills_dirs: [],
  deny_child_processes: false,
};
const session: NativeSession = {
  session_id: "session-1",
  conversation_id: "c-1",
  agent_id: "a-1",
  generation: 1,
  profile_id: profile.id,
  profile_generation: 1,
  native_id: "native-id",
  reference: "native.jsonl",
  state: "ready",
  error_code: "",
};
const json = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json" },
  });
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  localStorage.clear();
});

// Every component in this file reads its copy from the preference context. The
// default locale is Chinese, so the existing assertions still describe the zh UI.
function renderInPreferences(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}
beforeEach(() => {
  history.replaceState(null, "", "/");
  localStorage.setItem("groupbot.owner-token", "fixture-token");
});

it("saves only explicit trusted Profile references without model or credential fields", async () => {
  const fetch = vi.fn(async () => json(profile, 201));
  vi.stubGlobal("fetch", fetch);
  const saved = vi.fn();
  const user = userEvent.setup();
  renderInPreferences(
    <ProfileManager profiles={[]} onSaved={saved} onRefresh={async () => {}} />,
  );
  await user.click(screen.getByRole("button", { name: "登记 Profile" }));
  await user.type(screen.getByLabelText("Profile 名称"), profile.name);
  await user.type(
    screen.getByLabelText("Pi CLI 绝对路径"),
    profile.binary_path,
  );
  await user.type(screen.getByLabelText("工作目录绝对路径"), profile.cwd);
  await user.click(screen.getByLabelText(/我信任该 Profile/));
  await user.click(screen.getByRole("button", { name: "保存 Profile" }));
  await waitFor(() => expect(saved).toHaveBeenCalledWith(profile));
  const body = JSON.parse(
    String((fetch.mock.calls[0] as unknown as [string, RequestInit])[1].body),
  );
  expect(body).toEqual({
    name: profile.name,
    binary_path: profile.binary_path,
    cwd: profile.cwd,
    agent_dir: "",
    trust_mode: "personal_trusted_local",
    trust_acknowledged: true,
    max_run_seconds: 120,
    inherit_extensions: false,
    deny_child_processes: false,
    skills_dirs: [],
  });
});

it("sends extension inheritance only when the operator opts in", async () => {
  const saved = vi.fn();
  const fetch = vi.fn(async () =>
    json({ ...profile, inherit_extensions: true }, 201),
  );
  vi.stubGlobal("fetch", fetch);
  const user = userEvent.setup();
  renderInPreferences(
    <ProfileManager profiles={[]} onSaved={saved} onRefresh={async () => {}} />,
  );
  await user.click(screen.getByRole("button", { name: "登记 Profile" }));
  await user.type(screen.getByLabelText("Profile 名称"), profile.name);
  await user.type(
    screen.getByLabelText("Pi CLI 绝对路径"),
    profile.binary_path,
  );
  await user.type(screen.getByLabelText("工作目录绝对路径"), profile.cwd);
  await user.click(
    screen.getByLabelText(/继承该 Profile 的扩展、包和 MCP 服务/),
  );
  await user.click(screen.getByLabelText(/我信任该 Profile/));
  await user.click(screen.getByRole("button", { name: "保存 Profile" }));
  await waitFor(() => expect(saved).toHaveBeenCalled());
  const body = JSON.parse(
    String((fetch.mock.calls[0] as unknown as [string, RequestInit])[1].body),
  );
  expect(body.inherit_extensions).toBe(true);
});

it("shows which extension mode a saved Profile uses", () => {
  renderInPreferences(
    <ProfileManager
      profiles={[
        profile,
        {
          ...profile,
          id: "profile-2",
          name: "全量 Pi",
          inherit_extensions: true,
        },
      ]}
      onSaved={() => {}}
      onRefresh={async () => {}}
    />,
  );
  expect(screen.getByText(/仅 GroupBot 扩展/)).toBeInTheDocument();
  expect(screen.getByText(/继承扩展/)).toBeInTheDocument();
});

it("keeps Profile input and focuses the error on save failure", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json({ error: { code: "conflict", message: "conflict" } }, 409),
    ),
  );
  const user = userEvent.setup();
  renderInPreferences(
    <ProfileManager
      profiles={[]}
      onSaved={() => {}}
      onRefresh={async () => {}}
    />,
  );
  await user.click(screen.getByRole("button", { name: "登记 Profile" }));
  fireEvent.change(screen.getByLabelText("Profile 名称"), {
    target: { value: "保持草稿" },
  });
  fireEvent.change(screen.getByLabelText("Pi CLI 绝对路径"), {
    target: { value: "/pi" },
  });
  fireEvent.change(screen.getByLabelText("工作目录绝对路径"), {
    target: { value: "/work" },
  });
  await user.click(screen.getByLabelText(/我信任该 Profile/));
  await user.click(screen.getByRole("button", { name: "保存 Profile" }));
  expect(await screen.findByRole("alert")).toHaveFocus();
  expect(screen.getByLabelText("Profile 名称")).toHaveValue("保持草稿");
});

it("requires confirmation before archiving a Profile", async () => {
  const fetch = vi.fn(async () => new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetch);
  vi.spyOn(window, "confirm").mockReturnValue(false);
  const refresh = vi.fn(async () => {});
  const user = userEvent.setup();
  renderInPreferences(
    <ProfileManager
      profiles={[profile]}
      onSaved={() => {}}
      onRefresh={refresh}
    />,
  );
  await user.click(screen.getByRole("button", { name: "归档 Profile" }));
  expect(fetch).not.toHaveBeenCalled();
  expect(refresh).not.toHaveBeenCalled();
  expect(screen.getByText(profile.name)).toBeInTheDocument();
});

it("archives a Profile on 204 and refreshes the list", async () => {
  const fetch = vi.fn(async () => new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetch);
  vi.spyOn(window, "confirm").mockReturnValue(true);
  const refresh = vi.fn(async () => {});
  const user = userEvent.setup();
  renderInPreferences(
    <ProfileManager
      profiles={[profile]}
      onSaved={() => {}}
      onRefresh={refresh}
    />,
  );
  await user.click(screen.getByRole("button", { name: "归档 Profile" }));
  await waitFor(() => expect(refresh).toHaveBeenCalledTimes(1));
  expect(fetch).toHaveBeenCalledWith(
    "/api/v1/profiles/profile-1",
    expect.objectContaining({ method: "DELETE" }),
  );
});

it("keeps a Profile visible and explains an archival conflict", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json(
        { error: { code: "conflict", message: "Profile 仍被 Agent 使用" } },
        409,
      ),
    ),
  );
  vi.spyOn(window, "confirm").mockReturnValue(true);
  const user = userEvent.setup();
  renderInPreferences(
    <ProfileManager
      profiles={[profile]}
      onSaved={() => {}}
      onRefresh={async () => {}}
    />,
  );
  await user.click(screen.getByRole("button", { name: "归档 Profile" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "配置或状态已变化，或存在排队/运行/未知工作",
  );
  expect(screen.getByText(profile.name)).toBeInTheDocument();
});

it("renders GroupBot run history without native transcript replay", () => {
  renderInPreferences(
    <NativeHistoryPanel
      items={[
        {
          cursor: 7,
          type: "run.interrupted",
          occurred_at: "2026-12-03T00:00:00Z",
          run_id: "run-1",
          status: "interrupted",
          error_code: "recovery_required",
        },
      ]}
      loading={false}
      error=""
      hasMore={false}
      onRefresh={() => undefined}
      onMore={() => undefined}
    />,
  );
  expect(
    screen.getByRole("region", { name: "原生运行历史" }),
  ).toBeInTheDocument();
  expect(
    screen.getByText("仅显示 GroupBot 的运行与状态投影"),
  ).toBeInTheDocument();
  expect(screen.getByText(/不读取、不重放/)).toBeInTheDocument();
  expect(screen.getByText("已中断 · 需核对")).toBeInTheDocument();
});

it("shows a safe native startup diagnostic stage without exposing raw paths", () => {
  renderInPreferences(
    <NativeSessionStatus
      sessions={[
        {
          ...session,
          state: "degraded",
          error_code: "native_open_failed:open_rpc_state",
        },
      ]}
      loading={false}
      error=""
      ready
      profiles={[profile]}
      onRefresh={() => {}}
    />,
  );
  expect(screen.getByText(/诊断阶段：open_rpc_state/)).toBeInTheDocument();
  expect(screen.queryByText(/usr\/bin\/pi/)).not.toBeInTheDocument();
});

it("distinguishes unknown resources from a cancelled or resumable session", () => {
  renderInPreferences(
    <NativeSessionStatus
      sessions={[
        { ...session, state: "quarantined", error_code: "recovery_required" },
      ]}
      loading={false}
      error=""
      ready
      profiles={[profile]}
      onRefresh={() => {}}
    />,
  );
  expect(screen.getByText(/Pi 原生 · 资源状态未知/)).toBeInTheDocument();
  expect(screen.getByText(/不能通过新建会话绕过/)).toBeInTheDocument();
  expect(screen.getByText(/系统没有自动重跑/)).toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: /重新发送/ }),
  ).not.toBeInTheDocument();
});

function installNativeApi(state: NativeSession["state"] = "ready") {
  const agent = {
    id: "a-1",
    name: "原生伙伴",
    runtime: "pi-native",
    model_id: "",
  };
  const c = {
    id: "c-1",
    agent_id: agent.id,
    group_id: "",
    parent_id: "",
    title: "原生私聊",
  };
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const p = String(input);
    if (p.endsWith("/status"))
      return json({
        native_development: true,
        native_chat_ready: true,
        runtimes: ["pi-native"],
      });
    if (p.endsWith("/profiles")) return json({ items: [profile] });
    if (p.endsWith("/agents") && init?.method === "POST")
      return json({ ...agent, id: "a-2" }, 201);
    if (p.endsWith("/agents")) return json({ items: [agent] });
    if (p.endsWith("/conversations")) return json({ items: [c] });
    if (p.endsWith("/c-1")) return json(c);
    if (p.endsWith("/native-sessions"))
      return json({ items: [{ ...session, state }] });
    if (p.endsWith("/run-state"))
      return json({
        cursor: 10,
        runs: [
          {
            id: "r-1",
            conversation_id: c.id,
            agent_id: agent.id,
            status: "running",
          },
        ],
        previews: { "r-1": "重连前的输出" },
        preview_truncated: {},
      });
    if (p.includes("/messages?"))
      return json({
        items: [
          {
            id: "m-1",
            seq: 1,
            conversation_id: c.id,
            role: "user",
            content: "开始测试",
          },
        ],
      });
    if (p.includes("/events?")) return json({ items: [], next_cursor: 10 });
    if (p.endsWith("/events"))
      return new Response(
        new ReadableStream({
          start(controller) {
            controller.enqueue(new TextEncoder().encode(": connected\n\n"));
          },
        }),
      );
    return json({ items: [] });
  });
}

it("creates native Agent from Profile without platform model and traps keyboard focus", async () => {
  const fetch = installNativeApi();
  vi.stubGlobal("fetch", fetch);
  const user = userEvent.setup();
  renderApp();
  await screen.findByText("开始测试");
  fireEvent.keyDown(window, { key: "2", ctrlKey: true });
  await user.click(await screen.findByRole("button", { name: "创建 Agent" }));
  const dialog = screen.getByRole("dialog");
  expect(within(dialog).getByLabelText("工具载体")).toHaveValue("pi-native");
  expect(within(dialog).queryByLabelText("已配置模型")).not.toBeInTheDocument();
  await user.type(within(dialog).getByLabelText("Agent 名称"), "新的原生伙伴");
  const submit = within(dialog).getByRole("button", {
    name: "创建",
  });
  expect(submit).not.toBeDisabled();
  submit.focus();
  expect(submit).toHaveFocus();
  await user.tab();
  expect(
    within(dialog).getByRole("button", { name: "关闭弹窗" }),
  ).toHaveFocus();
  await user.click(submit);
  await waitFor(() =>
    expect(
      fetch.mock.calls.some(
        ([p, i]) => String(p).endsWith("/agents") && i?.method === "POST",
      ),
    ).toBe(true),
  );
  const body = JSON.parse(
    String(
      fetch.mock.calls.find(
        ([p, i]) => String(p).endsWith("/agents") && i?.method === "POST",
      )?.[1]?.body,
    ),
  );
  expect(body).toEqual({
    name: "新的原生伙伴",
    tool: "pi-native",
    profile_id: profile.id,
    profile_generation: 1,
  });
});

it("explains why a server without native supervision disables native sends and shows the reason in settings", async () => {
  const base = installNativeApi();
  vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) =>
    String(input).endsWith("/status")
      ? Promise.resolve(
          json({
            native_development: true,
            native_chat_ready: false,
            native_chat_unavailable_reason: "native_platform_unsupported",
            runtimes: ["mock"],
          }),
        )
      : base(input, init),
  );
  renderApp();
  expect(await screen.findByText(/运行原生 Pi 需要 Linux/)).toBeInTheDocument();
  expect(screen.getByLabelText("撰写消息")).toBeDisabled();
  fireEvent.keyDown(window, { key: "7", ctrlKey: true });
  const settings = (
    await screen.findByRole("heading", { name: "原生执行能力" })
  ).closest("section")!;
  expect(
    within(settings).getByText(/运行原生 Pi 需要 Linux/),
  ).toBeInTheDocument();
  expect(screen.queryByText(/配置 native_extension/)).not.toBeInTheDocument();
});

it("hydrates running output from snapshot and blocks sending into degraded native history", async () => {
  const fetch = installNativeApi("degraded");
  vi.stubGlobal("fetch", fetch);
  renderApp();
  expect(await screen.findByText("重连前的输出")).toBeInTheDocument();
  expect(screen.getByLabelText("撰写消息")).toBeDisabled();
  expect(screen.getByText(/Pi 原生 · 会话不可继续/)).toBeInTheDocument();
  expect(fetch.mock.calls.some(([p]) => String(p).endsWith("/run-state"))).toBe(
    true,
  );
});

it("keeps the current conversation isolated from late message responses", async () => {
  const base = installNativeApi();
  let resolveOld!: (response: Response) => void;
  const old = new Promise<Response>((resolve) => {
    resolveOld = resolve;
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      if (path.endsWith("/conversations"))
        return json({
          items: [
            {
              id: "c-1",
              agent_id: "a-1",
              title: "First private",
              group_id: "",
            },
            {
              id: "c-2",
              agent_id: "a-1",
              title: "Second private",
              group_id: "",
            },
          ],
        });
      if (path.includes("c-1/messages?")) return old;
      if (path.includes("c-2/messages?"))
        return json({
          items: [
            {
              id: "second-message",
              conversation_id: "c-2",
              seq: 1,
              role: "user",
              content: "Second context only",
            },
          ],
        });
      if (path.endsWith("c-2/run-state"))
        return json({
          cursor: 0,
          runs: [],
          previews: {},
          preview_truncated: {},
        });
      return base(input, init);
    }),
  );
  renderApp();
  await userEvent
    .setup()
    .click(await screen.findByRole("button", { name: /Second private/ }));
  expect(await screen.findByText("Second context only")).toBeInTheDocument();
  resolveOld(
    json({
      items: [
        {
          id: "old-message",
          conversation_id: "c-1",
          seq: 1,
          role: "user",
          content: "Old private content",
        },
      ],
    }),
  );
  await waitFor(() =>
    expect(screen.queryByText("Old private content")).not.toBeInTheDocument(),
  );
  expect(screen.getByText("Second context only")).toBeInTheDocument();
});

it("blocks a new native context when another session has quarantined resources", async () => {
  const base = installNativeApi("new");
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).endsWith("/status"))
        return json({
          native_development: true,
          native_chat_ready: true,
          native_execution_blocked: true,
          runtimes: ["pi-native"],
        });
      return base(input, init);
    }),
  );
  renderApp();
  // The chat column carries one blocking line; the full record is behind the
  // detail panel's native tab.
  expect(
    await screen.findByText(/新会话也不能绕过，需先核对进程与副作用/),
  ).toBeInTheDocument();
  expect(screen.getByLabelText("撰写消息")).toBeDisabled();
  await userEvent
    .setup()
    .click(screen.getByRole("button", { name: "查看详情" }));
  const panel = await screen.findByRole("tabpanel");
  expect(panel).toHaveTextContent(/原生执行已暂停/);
  expect(panel).toHaveTextContent(/当前新会话也不能绕过/);
});

it("keeps uncertain sends bound to the same content and request key after a gateway error", async () => {
  const base = installNativeApi();
  const attempts: { key: string | null; content: string }[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).endsWith("/messages") && init?.method === "POST") {
        attempts.push({
          key: new Headers(init.headers).get("Idempotency-Key"),
          content: JSON.parse(String(init.body)).content,
        });
        if (attempts.length === 1)
          return json(
            {
              error: { code: "gateway_error", message: "gateway unavailable" },
            },
            502,
          );
        return json({
          message: {
            id: "sent",
            conversation_id: "c-1",
            seq: 2,
            role: "user",
            content: attempts[1].content,
          },
          runs: [],
          replayed: true,
        });
      }
      return base(input, init);
    }),
  );
  renderApp();
  const user = userEvent.setup();
  const composer = await screen.findByLabelText("撰写消息");
  await waitFor(() => expect(composer).not.toBeDisabled());
  await user.type(composer, "uncertain instruction");
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  expect(
    (await screen.findAllByText(/发送结果尚未确认/)).length,
  ).toBeGreaterThan(0);
  await user.clear(composer);
  await user.type(composer, "different instruction");
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  expect(await screen.findByText(/上一条发送结果尚未确认/)).toBeInTheDocument();
  expect(attempts).toHaveLength(1);
  await user.clear(composer);
  await user.type(composer, "uncertain instruction");
  await user.click(screen.getByRole("button", { name: "发送消息" }));
  await waitFor(() => expect(composer).toHaveValue(""));
  expect(attempts).toHaveLength(2);
  expect(attempts[0].key).toBeTruthy();
  expect(attempts[1]).toEqual(attempts[0]);
});

it("refreshes display on network recovery even if the existing SSE connection never closes", async () => {
  const base = installNativeApi();
  let offline = false;
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    if (String(input).includes("/messages?") && offline)
      throw new TypeError("network offline");
    return base(input, init);
  });
  vi.stubGlobal("fetch", fetch);
  renderApp();
  await screen.findByText("开始测试");
  offline = true;
  fireEvent(window, new Event("offline"));
  expect(screen.getByLabelText("撰写消息")).toBeDisabled();
  const before = fetch.mock.calls.filter(([p]) =>
    String(p).includes("/messages?"),
  ).length;
  offline = false;
  fireEvent(window, new Event("online"));
  await waitFor(() =>
    expect(
      fetch.mock.calls.filter(([p]) => String(p).includes("/messages?")).length,
    ).toBeGreaterThan(before),
  );
  await waitFor(() =>
    expect(screen.getByLabelText("撰写消息")).not.toBeDisabled(),
  );
  expect(
    fetch.mock.calls.filter(([, init]) => init?.method === "POST"),
  ).toHaveLength(0);
});

it("guides installation on the service host and discovers Pi on retry", async () => {
  let installed = false;
  const fallback = installNativeApi();
  const fetch = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    if (path.endsWith("/discover-pi"))
      return Promise.resolve(
        json({ binary_path: installed ? "/tools/pi" : "", cwd: "/work" }),
      );
    if (path.endsWith("/profiles")) return Promise.resolve(json({ items: [] }));
    return fallback(input, init);
  });
  vi.stubGlobal("fetch", fetch);
  const user = userEvent.setup();
  renderApp();
  await screen.findByText("开始测试");
  fireEvent.keyDown(window, { key: "2", ctrlKey: true });
  await user.click(await screen.findByRole("button", { name: "创建 Agent" }));
  const dialog = within(screen.getByRole("dialog"));
  expect(
    await dialog.findByText(/npm install -g --ignore-scripts/),
  ).toBeVisible();
  await user.type(dialog.getByLabelText("Agent 名称"), "新助手");
  const create = dialog.getByRole("button", { name: "创建" });
  expect(create).toBeDisabled();
  installed = true;
  await user.click(dialog.getByRole("button", { name: "重新检测 Pi" }));
  await dialog.findByText("/tools/pi");
  expect(dialog.getByLabelText("已有 Profile")).toHaveValue("system");
  expect(create).toBeDisabled();
  await user.click(dialog.getByRole("checkbox", { name: /我信任此配置/ }));
  expect(create).toBeEnabled();
  expect(fetch.mock.calls.some(([, init]) => init?.method === "POST")).toBe(
    false,
  );
});

it("offers native Pi in a legacy workspace and explains the detected CLI without mutating data", async () => {
  const fetch = vi.fn(async (input: RequestInfo | URL) => {
    const path = String(input);
    if (path.endsWith("/status"))
      return json({
        native_development: false,
        native_chat_ready: false,
        runtimes: ["mock"],
      });
    if (path.endsWith("/profiles/discover-pi"))
      return json({ binary_path: "/home/owner/.local/bin/pi", cwd: "/work" });
    return json({ items: [] });
  });
  vi.stubGlobal("fetch", fetch);
  history.replaceState(null, "", "/?view=agents");
  const user = userEvent.setup();
  renderApp();
  await user.click(
    (await screen.findAllByRole("button", { name: /^创建 Agent$/ }))[0],
  );
  await user.type(screen.getByLabelText("Agent 名称"), "Installed Pi");
  await user.selectOptions(screen.getByLabelText("工具载体"), "pi-native");
  expect(screen.getByLabelText("工具载体")).toHaveValue("pi-native");
  expect(await screen.findByText(/服务已找到 Pi/)).toBeVisible();
  expect(screen.getByText("/home/owner/.local/bin/pi")).toBeVisible();
  expect(screen.getByText(/groupbot desktop --data-dir/)).toBeVisible();
  expect(screen.getByText(/原工作区的数据会保留/)).toBeVisible();
  expect(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: /^创建$/,
    }),
  ).toBeDisabled();
  expect(
    fetch.mock.calls.every(
      (call) =>
        (call as unknown as [string, RequestInit])[1]?.method !== "POST",
    ),
  ).toBe(true);
});
