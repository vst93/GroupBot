import { useCallback, useEffect, useState } from "react";
import { MessagesSquare, Plus, RefreshCw } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import type { Group, IMBinding } from "../lib/types";

// Platforms are a closed set because each needs its own callback secret on the
// server. Listing only what the server can verify keeps the UI from offering a
// binding that could never receive a verified event.
const platforms = ["feishu", "dingtalk", "telegram"];

export function IMBindings({
  group,
  onError,
}: {
  group: Group;
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [bindings, setBindings] = useState<IMBinding[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [platform, setPlatform] = useState("feishu");
  const [chatId, setChatId] = useState("");

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      setBindings(await api.imBindings(group.id));
    } catch (error) {
      onError(error instanceof Error ? error.message : t("im.loadFailed"));
    } finally {
      setLoading(false);
    }
  }, [group.id, onError, t]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const run = async (action: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await action();
      await refresh();
    } catch (error) {
      onError(error instanceof Error ? error.message : t("im.actionFailed"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="settings-card">
      <div className="settings-card-head">
        <div className="context-icon violet">
          <MessagesSquare size={16} />
        </div>
        <div>
          <h2>{t("im.title")}</h2>
          <p>{t("im.subtitle")}</p>
        </div>
        <button
          className="icon-button"
          aria-label={t("im.refresh")}
          onClick={() => void refresh()}
          disabled={busy}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {loading ? (
        <p className="field-hint">{t("im.loading")}</p>
      ) : bindings.length === 0 ? (
        <p className="field-hint">{t("im.empty")}</p>
      ) : (
        <ul className="mcp-list">
          {bindings.map((binding) => (
            <li key={binding.id}>
              <div className="mcp-copy">
                <b>{t(`im.platform.${binding.platform}`)}</b>
                <code>{binding.chat_id}</code>
                <span
                  className={`memory-state ${binding.status === "active" ? "active" : "archived"}`}
                >
                  {binding.status === "active"
                    ? t("im.active")
                    : t("im.revoked")}
                </span>
              </div>
              {binding.status === "active" && (
                <button
                  className="text-button danger-text"
                  disabled={busy}
                  onClick={() => {
                    if (!window.confirm(t("im.revokeConfirm"))) return;
                    void run(() =>
                      api.revokeIMBinding(binding.id, binding.revision),
                    );
                  }}
                >
                  {t("im.revoke")}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      <form
        className="knowledge-form"
        onSubmit={(event) => {
          event.preventDefault();
          void run(async () => {
            await api.bindIM(group.id, platform, chatId.trim());
            setChatId("");
          });
        }}
      >
        <label htmlFor="im-platform">{t("im.platformLabel")}</label>
        <select
          id="im-platform"
          value={platform}
          onChange={(event) => setPlatform(event.target.value)}
        >
          {platforms.map((id) => (
            <option key={id} value={id}>
              {t(`im.platform.${id}`)}
            </option>
          ))}
        </select>
        <label htmlFor="im-chat">{t("im.chatLabel")}</label>
        <input
          id="im-chat"
          required
          spellCheck={false}
          value={chatId}
          onChange={(event) => setChatId(event.target.value)}
          placeholder={platform === "telegram" ? "-1001234567890" : "oc_xxx"}
        />
        <p className="field-hint">
          {t("im.hintPrefix")}
          <code> /api/v1/integrations/im/{platform}/webhook</code>
          {t("im.hintSuffix")}
        </p>
        <button
          className="secondary-button"
          type="submit"
          disabled={busy || !chatId.trim()}
        >
          <Plus size={14} /> {t("im.bind")}
        </button>
      </form>
    </section>
  );
}
