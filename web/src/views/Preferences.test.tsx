import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { PreferencesProvider, translate, translationKeys } from "../lib/prefs";
import { App } from "./App";
import { renderApp } from "./testRender";

const agent = {
  id: "agent-1",
  name: "研究伙伴",
  runtime: "mock",
  model_id: "",
};
const conversation = {
  id: "conversation-1",
  agent_id: agent.id,
  group_id: "",
  parent_id: "",
  title: "产品方向",
  created_at: "2026-11-30T12:00:00Z",
};

function json(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  history.replaceState(null, "", "/?view=settings");
  localStorage.clear();
  localStorage.setItem("groupbot.owner-token", "valid-token");
  delete document.documentElement.dataset.theme;
  Object.defineProperty(navigator, "onLine", {
    configurable: true,
    value: true,
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const path = String(input);
      if (path.endsWith("/api/v1/status"))
        return json({
          version: "test",
          runtimes: ["mock"],
          event_transport: "sse",
        });
      if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
      if (path.endsWith("/api/v1/groups")) return json({ items: [] });
      if (path.endsWith("/api/v1/conversations/unread"))
        return json({ items: [], total: 0 });
      if (path.endsWith("/api/v1/conversations"))
        return json({ items: [conversation] });
      if (path.includes("/messages?"))
        return json({ items: [], next_cursor: 0 });
      if (path.includes("/events?after=latest"))
        return json({ items: [], next_cursor: 0 });
      if (path.includes("/events"))
        return new Response(new ReadableStream(), {
          status: 200,
          headers: { "Content-Type": "text/event-stream" },
        });
      return json({ items: [] });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  delete document.documentElement.dataset.theme;
});

describe("theme and language preferences", () => {
  it("switches theme, applies it to the document and persists it", async () => {
    renderApp();
    const dark = await screen.findByRole("button", { name: /深色/ });
    await userEvent.click(dark);
    // The theme is applied to <html> so CSS and the browser's own controls react.
    await waitFor(() =>
      expect(document.documentElement.dataset.theme).toBe("dark"),
    );
    expect(document.documentElement.style.colorScheme).toBe("dark");
    expect(localStorage.getItem("groupbot.theme")).toBe("dark");
    await userEvent.click(screen.getByRole("button", { name: /浅色/ }));
    await waitFor(() =>
      expect(document.documentElement.dataset.theme).toBe("light"),
    );
    expect(localStorage.getItem("groupbot.theme")).toBe("light");
  });

  it("switches the shell language and persists it", async () => {
    renderApp();
    // Chinese is the default, so the English label is the switch.
    const english = await screen.findByRole("button", { name: "English" });
    await userEvent.click(english);
    // Navigation, the composer and the document language all follow. The rail is
    // located by its stable class: its accessible name is itself translated, so
    // matching on the label would make the test depend on the thing under test.
    const rail = () => document.querySelector(".nav-rail") as HTMLElement;
    expect(
      await within(rail()).findByRole("button", { name: /Messages/ }),
    ).toBeTruthy();
    expect(document.documentElement.lang).toBe("en");
    expect(localStorage.getItem("groupbot.locale")).toBe("en");
    expect(translate("en", "composer.send")).toBe("Send message");
    // Switching back restores the Chinese shell.
    await userEvent.click(screen.getByRole("button", { name: "中文" }));
    expect(
      await within(rail()).findByRole("button", { name: /消息/ }),
    ).toBeTruthy();
    expect(document.documentElement.lang).toBe("zh-CN");
  });

  it("keeps both dictionaries in step and never invents a key", () => {
    // A key added to one language only would silently render as the key itself.
    expect(translationKeys("en")).toEqual(translationKeys("zh"));
    for (const key of translationKeys("zh")) {
      expect(translate("zh", key)).not.toBe(key);
      expect(translate("en", key)).not.toBe(key);
    }
    // An unknown key returns itself so a gap is visible rather than blank.
    expect(translate("en", "nope.missing")).toBe("nope.missing");
    // Parameters are substituted, and an unknown placeholder is left alone.
    expect(translate("en", "unread.count", { count: 3 })).toBe("3 unread");
    expect(translate("en", "unread.count", { other: 3 })).toBe(
      "{count} unread",
    );
  });

  it("names the tab, the link preview and the install manifest in the reader's language", async () => {
    // These three are read before any component renders, so a render test that only
    // looks at the DOM body would never see them. A Chinese title over an English UI
    // is the same defect as Chinese body copy.
    document.head.innerHTML = `
      <meta name="description" content="GroupBot：自托管的多 Agent 群聊协作工作台" />
      <link rel="manifest" href="/manifest.webmanifest" />
    `;
    renderApp();
    await screen.findByText("从一个问题开始。");
    expect(document.title).toBe("GroupBot · 自托管协作工作台");
    expect(
      document
        .querySelector('meta[name="description"]')
        ?.getAttribute("content"),
    ).toContain("自托管");
    expect(
      document.querySelector('link[rel="manifest"]')?.getAttribute("href"),
    ).toBe("/manifest.webmanifest");

    await userEvent.click(
      await screen.findByRole("button", { name: "English" }),
    );
    await waitFor(() =>
      expect(document.title).toBe(
        "GroupBot · Self-hosted collaboration workspace",
      ),
    );
    expect(
      document
        .querySelector('meta[name="description"]')
        ?.getAttribute("content"),
    ).toBe("GroupBot: a self-hosted workspace for multi-Agent collaboration");
    // An English reader installs an app whose name and description are English.
    expect(
      document.querySelector('link[rel="manifest"]')?.getAttribute("href"),
    ).toBe("/manifest.en.webmanifest");
  });

  it("leaves the login shell without changing the hook order", async () => {
    // Signing in used to blank the page: App returned the login shell above its own
    // hooks, so the logged-out render ran fewer hooks than the logged-in one and
    // React threw error #310. Every other test seeds a token, so nothing ever left
    // this screen. A page error is captured rather than asserted through the DOM,
    // because the crash unmounts the tree and the DOM simply goes empty.
    localStorage.clear();
    const errors: unknown[] = [];
    const onError = (event: ErrorEvent) =>
      errors.push(event.error ?? event.message);
    window.addEventListener("error", onError);
    try {
      renderApp();
      const field = await screen.findByLabelText(/令牌|token/i);
      await userEvent.type(field, "valid-token");
      await userEvent.click(
        screen.getByRole("button", { name: /进入|Enter/i }),
      );
      // The shell, not the login card, is what a successful sign-in renders.
      await waitFor(() =>
        expect(document.querySelector(".app-shell")).not.toBeNull(),
      );
      expect(document.getElementById("owner-token")).toBeNull();
      expect(errors.map(String).join("\n")).toBe("");
    } finally {
      window.removeEventListener("error", onError);
    }
  });

  it("applies a stored preference on mount without a flash of defaults", async () => {
    localStorage.setItem("groupbot.theme", "dark");
    localStorage.setItem("groupbot.locale", "en");
    render(
      <PreferencesProvider>
        <App />
      </PreferencesProvider>,
    );
    expect(
      await screen.findByRole("button", { name: /Messages/ }),
    ).toBeTruthy();
    expect(document.documentElement.dataset.theme).toBe("dark");
  });
});
