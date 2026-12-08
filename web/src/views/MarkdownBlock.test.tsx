import { describe, expect, it } from "vitest";
import { render } from "@testing-library/react";
import { PreferencesProvider } from "../lib/prefs";
import { MarkdownBlock } from "./MarkdownBlock";

// The component reads its copy-button labels from the preference context, so it
// must be mounted inside the provider.
function mount(ui: React.ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

describe("MarkdownBlock", () => {
  it("renders markdown structure instead of literal text", () => {
    const { container } = mount(
      <MarkdownBlock
        content={
          "## 结论\n\n- 第一点\n- 第二点\n\n| a | b |\n|---|---|\n| 1 | 2 |"
        }
      />,
    );
    expect(container.querySelector("h2")?.textContent).toBe("结论");
    expect(container.querySelectorAll("li")).toHaveLength(2);
    expect(container.querySelectorAll("td")).toHaveLength(2);
  });

  it("gives every code fence a copy button", () => {
    const { container } = mount(
      <MarkdownBlock content={"```js\nconst a = 1;\n```"} />,
    );
    expect(container.querySelectorAll(".code-block")).toHaveLength(1);
    expect(container.querySelector(".code-copy")?.textContent).toBe("复制");
    expect(container.querySelector("pre code")?.textContent).toContain(
      "const a = 1;",
    );
  });

  it("drops markup that could execute or restyle the app", () => {
    const { container } = mount(
      <MarkdownBlock
        content={
          '<img src=x onerror="alert(1)">\n\n[ok](https://example.com)\n\n[bad](javascript:alert(1))\n\n<script>alert(1)</script>'
        }
      />,
    );
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("onerror")).toBeNull();
    const links = Array.from(container.querySelectorAll("a"));
    expect(links[0]?.getAttribute("href")).toBe("https://example.com");
    expect(links[0]?.getAttribute("rel")).toContain("noreferrer");
    // A javascript: target keeps its text but loses the link.
    expect(links[1]?.getAttribute("href")).toBeNull();
  });
});
