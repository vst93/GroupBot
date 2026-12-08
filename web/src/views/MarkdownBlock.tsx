import { useEffect, useMemo, useRef, useState } from "react";
import { marked } from "marked";
import { Check, Copy } from "lucide-react";
import { usePreferences } from "../lib/prefs";

// Agent replies are Markdown: tables, headings, lists and code fences all used
// to show up as literal text. The output is rebuilt from an allowlist rather
// than injected as raw model HTML, so a reply cannot add markup to the app.
marked.setOptions({ gfm: true, breaks: true, async: false });

const ALLOWED_TAGS = new Set([
  "p",
  "br",
  "hr",
  "strong",
  "em",
  "del",
  "code",
  "pre",
  "blockquote",
  "ul",
  "ol",
  "li",
  "h1",
  "h2",
  "h3",
  "h4",
  "h5",
  "h6",
  "table",
  "thead",
  "tbody",
  "tr",
  "th",
  "td",
  "a",
  "span",
  "button",
]);

// Attributes are dropped except a safe http(s) href and the copy button's own
// marker, so no event handler, style or script survives.
function sanitize(root: ParentNode) {
  for (const element of Array.from(root.querySelectorAll("*"))) {
    const tag = element.tagName.toLowerCase();
    if (!ALLOWED_TAGS.has(tag)) {
      element.replaceWith(...Array.from(element.childNodes));
      continue;
    }
    const isCopy = element.classList.contains("code-copy");
    for (const attribute of Array.from(element.attributes)) {
      const name = attribute.name.toLowerCase();
      if (tag === "a" && name === "href") {
        if (!/^https?:\/\//i.test(attribute.value.trim()))
          element.removeAttribute("href");
        continue;
      }
      if (
        isCopy &&
        (name === "class" || name === "type" || name === "aria-label")
      )
        continue;
      element.removeAttribute(attribute.name);
    }
    if (tag === "a") {
      element.setAttribute("target", "_blank");
      element.setAttribute("rel", "noreferrer noopener");
    }
  }
}

function renderMarkdown(content: string): string {
  const holder = document.createElement("div");
  holder.innerHTML = marked.parse(content ?? "") as string;
  sanitize(holder);
  // Wrap every code fence so it can carry its own copy button.
  for (const pre of Array.from(holder.querySelectorAll("pre"))) {
    const wrapper = document.createElement("div");
    wrapper.className = "code-block";
    pre.replaceWith(wrapper);
    const button = document.createElement("button");
    button.type = "button";
    button.className = "code-copy";
    // The fence button is created imperatively, so it cannot read the
    // translator hook. It carries stable data attributes and the labels are
    // filled in by the component below, which does have the hook.
    button.setAttribute("data-copy-code", "true");
    button.textContent = "";
    wrapper.append(button, pre);
  }
  return holder.innerHTML;
}

export function MarkdownBlock({ content }: { content: string }) {
  const { t } = usePreferences();
  const html = useMemo(() => renderMarkdown(content), [content]);
  const ref = useRef<HTMLDivElement>(null);
  const [copied, setCopied] = useState<string | null>(null);
  const labels = { copy: t("shell.copy"), copied: t("shell.copied") };
  // One delegated listener covers every code fence, including fences created
  // after a streaming update.
  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    const onClick = (event: MouseEvent) => {
      const target = (event.target as HTMLElement).closest<HTMLElement>(
        ".code-copy",
      );
      if (!target) return;
      const code =
        target.parentElement?.querySelector("pre")?.textContent ?? "";
      void navigator.clipboard
        ?.writeText(code)
        .then(() => {
          target.textContent = labels.copied;
          setCopied(code);
          window.setTimeout(() => {
            target.textContent = labels.copy;
            setCopied(null);
          }, 1600);
        })
        .catch(() => undefined);
    };
    element.addEventListener("click", onClick);
    return () => element.removeEventListener("click", onClick);
  }, [labels.copied, labels.copy]);
  // The fence buttons are built imperatively, so their text and accessible name
  // are written here rather than in the markup. Without this they render with no
  // label at all, and in a non-Chinese locale the copy control would stay in the
  // language of whatever literal the generator used.
  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    for (const button of Array.from(
      element.querySelectorAll<HTMLElement>(".code-copy"),
    )) {
      button.setAttribute("aria-label", t("shell.copyCode"));
      if (!button.dataset.copiedState) button.textContent = labels.copy;
    }
  }, [html, labels.copy, t]);
  return (
    <div
      className="message-markdown"
      ref={ref}
      data-copied={copied ? "true" : undefined}
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}

export function CopyMessage({ text }: { text: string }) {
  const { t } = usePreferences();
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className="message-copy"
      aria-label={t("shell.copyMessage")}
      onClick={() => {
        void navigator.clipboard
          ?.writeText(text)
          .then(() => {
            setCopied(true);
            window.setTimeout(() => setCopied(false), 1600);
          })
          .catch(() => setCopied(false));
      }}
    >
      {copied ? <Check size={12} /> : <Copy size={12} />}
      {copied ? t("shell.copied") : t("shell.copy")}
    </button>
  );
}
