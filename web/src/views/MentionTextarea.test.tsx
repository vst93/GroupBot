import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/react";
import {
  MentionTextarea,
  filterCandidates,
  mentionQueryAt,
  mentionedAgentIds,
} from "./MentionTextarea";
import { PreferencesProvider } from "../lib/prefs";

afterEach(cleanup);

// The composer reads its attachment labels from the preference context.
function renderWithPrefs(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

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

describe("attachment strip", () => {
  it("lists pending uploads and removes one by id", async () => {
    const onRemove = vi.fn();
    const { getByRole, getByText } = renderWithPrefs(
      <MentionTextarea
        value=""
        onChange={() => undefined}
        onSubmit={() => undefined}
        candidates={[]}
        placeholder="写点什么"
        ariaLabel="撰写消息"
        attachments={[
          {
            id: "a1",
            filename: "笔记.md",
            size_bytes: 2048,
            media_type: "text/markdown",
          },
          {
            id: "a2",
            filename: "report.pdf",
            size_bytes: 3 * 1024 * 1024,
            media_type: "application/pdf",
          },
        ]}
        onRemoveAttachment={onRemove}
      />,
    );
    expect(getByText("笔记.md")).toBeTruthy();
    // Sizes are rendered so an upload is identifiable before sending.
    expect(getByText("2 KB")).toBeTruthy();
    expect(getByText("3.0 MB")).toBeTruthy();
    fireEvent.click(getByRole("button", { name: "移除附件 笔记.md" }));
    expect(onRemove).toHaveBeenCalledWith("a1");
  });

  it("shows an attachment error without blocking the input", () => {
    const { getByRole, getByText } = renderWithPrefs(
      <MentionTextarea
        value=""
        onChange={() => undefined}
        onSubmit={() => undefined}
        candidates={[]}
        placeholder="写点什么"
        ariaLabel="撰写消息"
        attachmentError="payload.exe 超过 8 MiB 上限。"
      />,
    );
    expect(getByText("payload.exe 超过 8 MiB 上限。")).toBeTruthy();
    expect(getByRole("textbox", { name: "撰写消息" })).not.toBeDisabled();
  });
});
