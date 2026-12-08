import { useEffect, useMemo, useRef, useState } from "react";
import { marked } from "marked";
import { Check, Copy } from "lucide-react";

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
    button.setAttribute("aria-label", "复制代码");
    button.textContent = "复制";
    wrapper.append(button, pre);
  }
  return holder.innerHTML;
}

export function MarkdownBlock({ content }: { content: string }) {
  const html = useMemo(() => renderMarkdown(content), [content]);
  const ref = useRef<HTMLDivElement>(null);
  const [copied, setCopied] = useState<string | null>(null);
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
          target.textContent = "已复制";
          setCopied(code);
          window.setTimeout(() => {
            target.textContent = "复制";
            setCopied(null);
          }, 1600);
        })
        .catch(() => undefined);
    };
    element.addEventListener("click", onClick);
    return () => element.removeEventListener("click", onClick);
  }, []);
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
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className="message-copy"
      aria-label="复制这条消息"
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
      {copied ? "已复制" : "复制"}
    </button>
  );
}
