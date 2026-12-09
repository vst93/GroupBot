import { describe, expect, it } from "vitest";
import { translate } from "../lib/prefs";
import { conversationLabel } from "./App";

const t = (key: string) => translate("zh", key);

describe("conversationLabel", () => {
  it("names a stored placeholder in the reader's language", () => {
    // Older servers wrote an English placeholder into every untitled conversation.
    // Printing it back would put English in a Chinese sidebar, so the stored value
    // must not win over the reader's language.
    expect(conversationLabel({ id: "c1", title: "New conversation" }, t)).toBe(
      "未命名会话",
    );
    expect(conversationLabel({ id: "c1", title: "" }, t)).toBe("未命名会话");
  });

  it("keeps a title the user actually typed", () => {
    expect(conversationLabel({ id: "c1", title: "产品方向" }, t)).toBe(
      "产品方向",
    );
    // A title that merely resembles the placeholder is still the user's own text.
    expect(
      conversationLabel({ id: "c1", title: "New conversation plan" }, t),
    ).toBe("New conversation plan");
  });

  it("names a group's main conversation without repeating the group name", () => {
    const group = { name: "测试小组", main_conversation_id: "c1" };
    expect(conversationLabel({ id: "c1", title: "Main" }, t, group)).toBe(
      "主讨论",
    );
    expect(conversationLabel({ id: "c1", title: "" }, t, group)).toBe("主讨论");
    // A real title on the main conversation is still honoured.
    expect(conversationLabel({ id: "c1", title: "周会" }, t, group)).toBe(
      "周会",
    );
    // A sibling conversation in the same group is not the main one.
    expect(conversationLabel({ id: "c2", title: "" }, t, group)).toBe(
      "未命名会话",
    );
  });
});
