import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderApp } from "./testRender";

// The docs claim the navigation and conversation shell switch to English. That
// claim was false once already: the rail kept hard-coded Chinese labels while the
// dictionary was being used for the nav items only. A dictionary test cannot catch
// that, because the strings simply were not in the dictionary. So this test
// renders the real shell in English and asserts no CJK remains in it.
const CJK = /[\u4e00-\u9fff]/;

// cjkLeaks scans text nodes AND accessible names. Scanning only elements that
// have no children was the blind spot that let an icon+label button stay Chinese:
// <button><svg/><span>新建会话</span></button> has children, so it was skipped,
// and aria-label/title/placeholder were never inspected at all.
function cjkLeaks(root: Element, userData: string[] = []): string[] {
  const leaks: string[] = [];
  const consider = (where: string, value: string | null) => {
    if (!value) return;
    let rest = value.trim();
    if (!rest) return;
    // A user-supplied name can appear inside an English sentence, so strip it
    // before deciding whether what remains is interface copy.
    for (const item of userData) rest = rest.split(item).join("");
    if (CJK.test(rest)) leaks.push(`${where}: ${value.trim()}`);
  };
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) {
    const node = walker.currentNode;
    const parent = node.parentElement;
    consider(
      (parent?.className || parent?.tagName || "text").toString(),
      node.textContent,
    );
  }
  for (const element of root.querySelectorAll(
    "[aria-label], [title], [placeholder]",
  )) {
    const name = (element.className || element.tagName).toString();
    consider(`${name}[aria-label]`, element.getAttribute("aria-label"));
    consider(`${name}[title]`, element.getAttribute("title"));
    consider(`${name}[placeholder]`, element.getAttribute("placeholder"));
  }
  return [...new Set(leaks)];
}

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
  history.replaceState(null, "", "/");
  localStorage.clear();
  localStorage.setItem("groupbot.owner-token", "valid-token");
  // Start in English so the shell must render without falling back to Chinese.
  localStorage.setItem("groupbot.locale", "en");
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
});

describe("English shell", () => {
  it("renders the navigation rail and chat shell without Chinese text", async () => {
    renderApp();
    // Wait for the workspace to load so the shell is fully populated.
    await screen.findByText("Start with a question.");
    const shell = document.querySelector(".app-shell") as HTMLElement;
    expect(shell).toBeTruthy();
    // User data is not interface copy: the agent name and conversation title are
    // whatever the Owner typed, so Chinese there is correct, not a gap.
    const leaked = cjkLeaks(shell, [conversation.title, agent.name]);
    // No interface string in the shell may stay Chinese.
    expect(leaked.join(" | ")).toBe("");
  });

  it("uses the English labels for the rail and the composer", async () => {
    renderApp();
    await screen.findByText("Start with a question.");
    const rail = document.querySelector(".nav-rail") as HTMLElement;
    // The rail's own accessible name is translated too, not just its items.
    expect(rail.getAttribute("aria-label")).toBe("Primary navigation");
    expect(rail.textContent).toContain("My workspace");
    expect(rail.textContent).toContain("Self-hosted");
    expect(rail.textContent).toContain("Owner");
    expect(rail.textContent).toContain("Single-user workspace");
    // The connection label is translated, but which of the four words appears
    // depends on the SSE stream, so assert the language rather than the word.
    expect(rail.textContent).toMatch(
      /Connected|Connecting|Reconnecting|Offline/,
    );
    // The composer's placeholder follows the language.
    const composer = await screen.findByLabelText("Compose message");
    expect(composer.getAttribute("placeholder")).toContain("Message");
  });
});

// The login screen is the first thing a user sees, and it was entirely
// hard-coded Chinese: title, copy, token placeholder, submit label, security
// note, footer and the service switcher. It is covered by the same rule as the
// shell, because "the interface language switches" is false if the first screen
// does not switch.
describe("English login screen", () => {
  it("renders without Chinese text when no credential is present", async () => {
    // No token: the app must show the login screen.
    localStorage.removeItem("groupbot.owner-token");
    renderApp();
    const title = await screen.findByText("Keep collaboration clear.");
    expect(title).toBeTruthy();
    const shell = document.querySelector(".login-shell") as HTMLElement;
    expect(shell).toBeTruthy();
    // The host name is data, not copy.
    const leaked = cjkLeaks(shell, [location.host]);
    expect(leaked.join(" | ")).toBe("");
  });
});

// Surfaces that only exist after an interaction. A test that only renders the
// default view cannot see them, which is exactly how the new-conversation modal
// and the reference picker stayed Chinese while the shell was reported clean.
describe("English surfaces behind an interaction", () => {
  it("renders the new-conversation modal without Chinese text", async () => {
    renderApp();
    await screen.findByText("Start with a question.");
    await userEvent.click(
      screen.getByRole("button", { name: "New conversation" }),
    );
    const modal = document.querySelector(".create-modal") as HTMLElement;
    expect(modal).toBeTruthy();
    const leaked = cjkLeaks(modal, [agent.name, conversation.title]);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the reference picker without Chinese text", async () => {
    renderApp();
    await screen.findByText("Start with a question.");
    await userEvent.click(screen.getByRole("button", { name: /产品方向/ }));
    await userEvent.click(
      await screen.findByLabelText("Quote another conversation"),
    );
    const picker = document.querySelector(".ref-picker") as HTMLElement;
    expect(picker).toBeTruthy();
    const leaked = cjkLeaks(picker, [agent.name, conversation.title]);
    expect(leaked.join(" | ")).toBe("");
  });
});
