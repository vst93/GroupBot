import { useEffect, useRef } from "react";
import { api, getToken, handleUnauthorized } from "./api";
import { tNow } from "./prefs";
import type { Event, Message, RuntimeEvent } from "./types";

export type StreamHandlers = {
  onEvent: (event: Event) => void;
  onState: (state: "connecting" | "live" | "reconnecting" | "offline") => void;
};

type Frame = { id: number; event: string; data: string };

// A dedicated error type keeps the reconnect loop from matching on the message
// text, which is translated and would therefore change with the locale.
class TokenExpiredError extends Error {}
function parseFrame(block: string): Frame | undefined {
  let id = 0;
  let event = "message";
  const data: string[] = [];
  for (const line of block.split("\n")) {
    if (!line || line.startsWith(":")) continue;
    const colon = line.indexOf(":");
    const field = colon < 0 ? line : line.slice(0, colon);
    const value = colon < 0 ? "" : line.slice(colon + 1).replace(/^ /, "");
    if (field === "id" && /^\d+$/.test(value)) id = Number(value);
    else if (field === "event") event = value || "message";
    else if (field === "data") data.push(value);
  }
  if (!data.length) return undefined;
  try {
    const parsed = JSON.parse(data.join("\n")) as Event;
    return {
      id: parsed.cursor || id,
      event: parsed.type || event,
      data: JSON.stringify(parsed),
    };
  } catch {
    return undefined;
  }
}

export function useConversationStream(
  conversationId: string | undefined,
  initialCursor: number,
  handlers: StreamHandlers,
) {
  const callback = useRef(handlers);
  callback.current = handlers;

  useEffect(() => {
    if (!conversationId) return;
    let stopped = false;
    let controller: AbortController | undefined;
    let cursor = initialCursor;
    let retry = 0;
    let heartbeatAt = Date.now();
    callback.current.onState("connecting");

    const accept = (event: Event) => {
      if (
        stopped ||
        event.conversation_id !== conversationId ||
        event.cursor <= cursor
      )
        return;
      cursor = event.cursor;
      callback.current.onEvent(event);
    };
    const replay = async () => {
      const page = await api.eventPage(
        conversationId,
        cursor < 0 && initialCursor < 0 ? "latest" : cursor,
      );
      if (cursor < 0 && initialCursor < 0) cursor = page.next_cursor ?? 0;
      for (const event of page.items) accept(event);
    };
    const reconnectLoop = async () => {
      while (!stopped) {
        try {
          await replay();
          if (stopped) break;
          controller = new AbortController();
          const headers = new Headers({ Accept: "text/event-stream" });
          const token = getToken();
          if (token) headers.set("Authorization", `Bearer ${token}`);
          if (cursor > 0) headers.set("Last-Event-ID", String(cursor));
          const response = await fetch(api.eventsUrl(conversationId), {
            headers,
            signal: controller.signal,
            cache: "no-store",
            credentials: "same-origin",
          });
          if (stopped) {
            await response.body?.cancel();
            break;
          }
          if (!response.ok || !response.body) {
            if (response.status === 401) {
              handleUnauthorized();
              throw new TokenExpiredError(tNow("sse.tokenExpired"));
            }
            throw new Error(
              tNow("sse.streamUnavailable", { status: response.status }),
            );
          }
          retry = 0;
          heartbeatAt = Date.now();
          callback.current.onState("live");
          const reader = response.body.getReader();
          const decoder = new TextDecoder();
          let pending = "";
          while (!stopped) {
            const result = await reader.read();
            if (result.done) break;
            pending += decoder
              .decode(result.value, { stream: true })
              .replace(/\r\n/g, "\n");
            let boundary = pending.indexOf("\n\n");
            while (boundary >= 0) {
              const block = pending.slice(0, boundary);
              pending = pending.slice(boundary + 2);
              heartbeatAt = Date.now();
              const frame = parseFrame(block);
              if (frame) {
                try {
                  accept(JSON.parse(frame.data) as Event);
                } catch {
                  // Invalid frames are ignored; cursor only advances on valid persistent events.
                }
              }
              boundary = pending.indexOf("\n\n");
            }
          }
        } catch (error) {
          if (stopped) break;
          if (error instanceof TokenExpiredError) {
            callback.current.onState("offline");
            break;
          }
        }
        if (stopped) break;
        callback.current.onState(navigator.onLine ? "reconnecting" : "offline");
        const delay = Math.min(10_000, 500 * 2 ** Math.min(retry, 5));
        retry += 1;
        await new Promise<void>((resolve) => {
          let settled = false;
          const finish = () => {
            if (settled) return;
            settled = true;
            window.clearTimeout(timer);
            window.removeEventListener("online", finish);
            resolve();
          };
          const timer = window.setTimeout(finish, delay);
          window.addEventListener("online", finish, { once: true });
        });
      }
      void heartbeatAt;
    };
    void reconnectLoop();
    return () => {
      stopped = true;
      controller?.abort();
    };
  }, [conversationId, initialCursor]);
}

export function useOnlineStatus(onChange: (online: boolean) => void) {
  const callback = useRef(onChange);
  callback.current = onChange;
  useEffect(() => {
    const online = () => callback.current(true);
    const offline = () => callback.current(false);
    window.addEventListener("online", online);
    window.addEventListener("offline", offline);
    return () => {
      window.removeEventListener("online", online);
      window.removeEventListener("offline", offline);
    };
  }, []);
}

export function messageFromEvent(
  data: RuntimeEvent,
  conversationId: string,
): Message | undefined {
  if (
    !data.id ||
    !data.role ||
    data.seq === undefined ||
    data.content === undefined
  )
    return undefined;
  return {
    id: data.id,
    conversation_id: conversationId,
    seq: data.seq,
    role: data.role,
    content: data.content,
    author_agent_id: data.author_agent_id ?? "",
    created_at: data.created_at ?? new Date().toISOString(),
  };
}
