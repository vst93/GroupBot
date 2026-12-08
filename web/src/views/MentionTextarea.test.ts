import { describe, expect, it } from "vitest";
import {
  filterCandidates,
  mentionQueryAt,
  mentionedAgentIds,
} from "./MentionTextarea";

const members = [
  { id: "a1", name: "Ann" },
  { id: "a2", name: "Ann Lee" },
  { id: "a3", name: "研究员" },
];

describe("mention autocomplete", () => {
  it("opens only for an @ that starts a word", () => {
    expect(mentionQueryAt("@", 1)).toEqual({ start: 0, query: "" });
    expect(mentionQueryAt("你好 @An", 6)).toEqual({ start: 3, query: "An" });
    // E-mail addresses and mid-word @ never open the picker.
    expect(mentionQueryAt("me@example.com", 6)).toBeNull();
    expect(mentionQueryAt("abc@", 4)).toBeNull();
    expect(mentionQueryAt("@Ann Lee", 8)).toBeNull();
  });

  it("ranks prefix matches before partial matches", () => {
    expect(filterCandidates(members, "Ann").map((m) => m.id)).toEqual([
      "a1",
      "a2",
    ]);
    expect(filterCandidates(members, "Lee").map((m) => m.id)).toEqual(["a2"]);
    expect(filterCandidates(members, "研究").map((m) => m.id)).toEqual(["a3"]);
    expect(filterCandidates(members, "").map((m) => m.id)).toEqual([
      "a1",
      "a2",
      "a3",
    ]);
  });

  it("derives mentions from the text and prefers the longest name", () => {
    expect(mentionedAgentIds("@Ann Lee 请看", members)).toEqual(["a2"]);
    expect(mentionedAgentIds("@Ann 和 @研究员 都看", members)).toEqual([
      "a1",
      "a3",
    ]);
    // Deleting the mention removes the recipient instead of keeping it hidden.
    expect(mentionedAgentIds("请看", members)).toEqual([]);
    expect(mentionedAgentIds("@Nobody 请看", members)).toEqual([]);
  });
});
