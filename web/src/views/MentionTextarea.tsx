import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";

export type MentionCandidate = { id: string; name: string };

// A mention is an "@" at the start of the text or right after whitespace, with
// no whitespace between it and the caret. That keeps e-mail addresses and
// mid-word "@" from opening the picker.
export function mentionQueryAt(
  text: string,
  caret: number,
): { start: number; query: string } | null {
  if (caret < 1 || caret > text.length) return null;
  let start = -1;
  for (let index = caret - 1; index >= 0; index--) {
    const char = text[index];
    if (char === "@") {
      start = index;
      break;
    }
    if (/\s/.test(char)) return null;
  }
  if (start < 0) return null;
  if (start > 0 && !/\s/.test(text[start - 1])) return null;
  return { start, query: text.slice(start + 1, caret) };
}

export function filterCandidates(
  candidates: MentionCandidate[],
  query: string,
): MentionCandidate[] {
  const needle = query.trim().toLocaleLowerCase();
  if (!needle) return candidates;
  const prefix: MentionCandidate[] = [];
  const partial: MentionCandidate[] = [];
  for (const candidate of candidates) {
    const name = candidate.name.toLocaleLowerCase();
    if (name.startsWith(needle)) prefix.push(candidate);
    else if (name.includes(needle)) partial.push(candidate);
  }
  return [...prefix, ...partial];
}

// Mentions are derived from the text instead of tracked as separate state, so a
// deleted "@Name" can never leave a stale recipient behind. Longer names win,
// so "@Ann Lee" is not read as "@Ann".
export function mentionedAgentIds(
  text: string,
  candidates: MentionCandidate[],
): string[] {
  const found = new Set<string>();
  const ordered = [...candidates].sort((a, b) => b.name.length - a.name.length);
  let rest = text;
  for (const candidate of ordered) {
    const token = `@${candidate.name}`;
    if (rest.includes(token)) {
      found.add(candidate.id);
      rest = rest.split(token).join(" ");
    }
  }
  return [...found].sort();
}

export function MentionTextarea({
  value,
  onChange,
  onSubmit,
  candidates,
  disabled,
  placeholder,
  ariaLabel,
  attachLabel,
  attachments,
  onAttach,
  onRemoveAttachment,
  attachmentError,
}: {
  value: string;
  onChange: (next: string) => void;
  onSubmit: () => void;
  candidates: MentionCandidate[];
  disabled?: boolean;
  placeholder: string;
  ariaLabel: string;
  attachLabel?: string;
  // Uploads are already committed server-side before sending; the composer only
  // lists them and lets you remove one before it is bound to the message.
  attachments?: {
    id: string;
    filename: string;
    size_bytes: number;
    media_type: string;
  }[];
  onAttach?: (files: FileList) => void;
  onRemoveAttachment?: (id: string) => void;
  attachmentError?: string;
}) {
  const { t } = usePreferences();
  const ref = useRef<HTMLTextAreaElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const [picker, setPicker] = useState<{
    start: number;
    end: number;
    active: number;
  } | null>(null);
  const [pendingCaret, setPendingCaret] = useState<number | null>(null);

  const options = useMemo(
    () =>
      picker
        ? filterCandidates(
            candidates,
            value.slice(picker.start + 1, picker.end),
          )
        : [],
    [candidates, picker, value],
  );

  // Restore the caret after React commits the inserted name.
  useLayoutEffect(() => {
    if (pendingCaret === null) return;
    const element = ref.current;
    if (element) {
      element.focus();
      element.setSelectionRange(pendingCaret, pendingCaret);
    }
    setPendingCaret(null);
  }, [pendingCaret]);

  useEffect(() => {
    if (!picker) return;
    const element = listRef.current?.querySelector<HTMLElement>(
      '[aria-selected="true"]',
    );
    // jsdom has no scrollIntoView; the guard keeps keyboard navigation testable.
    element?.scrollIntoView?.({ block: "nearest" });
  }, [picker]);

  const close = useCallback(() => setPicker(null), []);

  const sync = (element: HTMLTextAreaElement) => {
    const caret = element.selectionStart ?? 0;
    const found = mentionQueryAt(element.value, caret);
    if (!found) {
      setPicker(null);
      return;
    }
    setPicker({ start: found.start, end: caret, active: 0 });
  };

  const insert = (candidate: MentionCandidate) => {
    if (!picker) return;
    const next =
      value.slice(0, picker.start) +
      `@${candidate.name} ` +
      value.slice(picker.end);
    onChange(next);
    setPendingCaret(picker.start + candidate.name.length + 2);
    setPicker(null);
  };

  const visible = picker !== null && candidates.length > 0;

  return (
    <div className="mention-composer">
      {(attachments?.length ?? 0) > 0 && (
        <ul
          className="attachment-strip"
          aria-label={t("composer.pendingAttachments")}
        >
          {attachments?.map((item) => (
            <li key={item.id}>
              {isImage(item) && (
                <AttachmentThumb id={item.id} filename={item.filename} />
              )}
              <span className="attachment-name">{item.filename}</span>
              <span className="attachment-size">
                {formatSize(item.size_bytes)}
              </span>
              <button
                type="button"
                aria-label={t("composer.removeAttachment", {
                  name: item.filename,
                })}
                onClick={() => onRemoveAttachment?.(item.id)}
                disabled={disabled}
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
      {attachmentError && (
        <p className="attachment-error" role="alert">
          {attachmentError}
        </p>
      )}
      <textarea
        ref={ref}
        id="composer-input"
        rows={1}
        value={value}
        placeholder={placeholder}
        aria-label={ariaLabel}
        aria-autocomplete="list"
        aria-expanded={visible && options.length > 0}
        aria-controls={visible ? "mention-options" : undefined}
        disabled={disabled}
        onChange={(event) => {
          onChange(event.target.value);
          sync(event.target);
        }}
        onClick={(event) => sync(event.currentTarget)}
        onBlur={() => window.setTimeout(close, 120)}
        onKeyDown={(event) => {
          if (visible && options.length > 0) {
            if (event.key === "ArrowDown" || event.key === "ArrowUp") {
              event.preventDefault();
              const step = event.key === "ArrowDown" ? 1 : -1;
              setPicker((current) =>
                current
                  ? {
                      ...current,
                      active:
                        (current.active + step + options.length) %
                        options.length,
                    }
                  : current,
              );
              return;
            }
            if (event.key === "Escape") {
              event.preventDefault();
              close();
              return;
            }
            if (event.key === "Enter" || event.key === "Tab") {
              event.preventDefault();
              insert(options[picker?.active ?? 0]);
              return;
            }
          }
          if (
            event.key === "Enter" &&
            !event.shiftKey &&
            !event.nativeEvent.isComposing
          ) {
            event.preventDefault();
            close();
            onSubmit();
          }
        }}
      />
      {onAttach && (
        <label className="attach-button" title={attachLabel}>
          <input
            type="file"
            multiple
            hidden
            // PDFs are accepted because their text layer is extracted at
            // upload; a scan is still uploadable and is reported as a scan.
            accept=".txt,.md,.csv,.json,.xml,.html,.go,.py,.js,.ts,.png,.jpg,.jpeg,.gif,.webp,.pdf"
            disabled={disabled}
            onChange={(event) => {
              if (event.target.files?.length) onAttach(event.target.files);
              event.target.value = "";
            }}
          />
          {attachLabel ?? t("composer.attach")}
        </label>
      )}
      {visible && options.length > 0 && (
        <div
          className="mention-options"
          id="mention-options"
          role="listbox"
          aria-label={t("composer.mentionMembers")}
          ref={listRef}
        >
          {options.map((candidate, index) => (
            <button
              type="button"
              key={candidate.id}
              role="option"
              aria-selected={index === (picker?.active ?? 0)}
              className={index === (picker?.active ?? 0) ? "active" : ""}
              // Keep the textarea focused so the caret stays where it was.
              onMouseDown={(event) => {
                event.preventDefault();
                insert(candidate);
              }}
            >
              <span className="mention-avatar" aria-hidden="true">
                {candidate.name.slice(0, 1)}
              </span>
              {candidate.name}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function isImage(item: { media_type: string }) {
  return item.media_type.startsWith("image/");
}

// The download endpoint forces attachment disposition and requires the bearer
// token, so an <img src> cannot use it. The bytes are fetched with the same
// authorized request helper and exposed as an object URL, which is revoked when
// the attachment leaves the composer.
function AttachmentThumb({ id, filename }: { id: string; filename: string }) {
  const [url, setUrl] = useState<string | null>(null);
  useEffect(() => {
    let current = true;
    let objectURL: string | null = null;
    void api
      .attachmentBlob(id)
      .then((blob) => {
        if (!current) return;
        objectURL = URL.createObjectURL(blob);
        setUrl(objectURL);
      })
      .catch(() => undefined);
    return () => {
      current = false;
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [id]);
  if (!url)
    return <span className="attachment-thumb placeholder" aria-hidden="true" />;
  return (
    <img className="attachment-thumb" src={url} alt={filename} loading="lazy" />
  );
}
