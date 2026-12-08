import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, saveToken } from "./api";
import { applyPrefs } from "./prefs";

// The service sends an error code plus an English sentence. A Chinese reader must
// not see that sentence, but a code can carry more than one meaning: "conflict"
// covers several distinct refusals, and replacing a specific one with generic copy
// would hide what actually went wrong. These cases pin both halves of that rule.
function failWith(body: unknown, status = 409) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => Response.json(body, { status })),
  );
}

beforeEach(() => {
  saveToken("fixture-token");
});

afterEach(() => {
  vi.unstubAllGlobals();
  applyPrefs("zh", "light");
});

async function messageFrom(call: () => Promise<unknown>): Promise<string> {
  try {
    await call();
  } catch (error) {
    if (error instanceof ApiError) return error.message;
    throw error;
  }
  throw new Error("the request unexpectedly succeeded");
}

describe("service error copy", () => {
  it("translates the generic sentence for a known code", async () => {
    applyPrefs("zh", "light");
    failWith({
      error: { code: "not_found", message: "Resource not found" },
    });
    const message = await messageFrom(() => api.conversation("missing"));
    expect(message).toBe("找不到该资源。");
  });

  it("passes the service sentence through unchanged for an English reader", async () => {
    applyPrefs("en", "light");
    failWith({
      error: { code: "not_found", message: "Resource not found" },
    });
    const message = await messageFrom(() => api.conversation("missing"));
    // English needs no translation table, and the service's own wording is the
    // most accurate description of what it refused.
    expect(message).toBe("Resource not found");
  });

  it("keeps a sentence the table does not know", async () => {
    applyPrefs("zh", "light");
    // A sentence written for this refusal only, with no entry in the table: the
    // reader gets the service's own wording rather than a generic paraphrase.
    failWith({ error: { code: "conflict", message: "存在活动工作" } });
    const message = await messageFrom(() =>
      api.archiveConversation("conversation-1"),
    );
    expect(message).toBe("存在活动工作");
  });

  it("falls back to the server sentence for a code it does not know", async () => {
    applyPrefs("zh", "light");
    failWith(
      { error: { code: "some_future_code", message: "Brand new reason" } },
      400,
    );
    const message = await messageFrom(() => api.conversation("missing"));
    // Showing the server's own English beats showing nothing at all.
    expect(message).toBe("Brand new reason");
  });

  it("exposes the code so callers can branch on it", async () => {
    applyPrefs("zh", "light");
    failWith(
      { error: { code: "queue_full", message: "Pending run limit reached" } },
      429,
    );
    try {
      await api.conversation("missing");
    } catch (error) {
      expect(error).toBeInstanceOf(ApiError);
      expect((error as ApiError).code).toBe("queue_full");
      expect((error as ApiError).message).toBe("排队运行已达上限。");
      return;
    }
    throw new Error("the request unexpectedly succeeded");
  });
});
