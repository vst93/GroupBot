import { useCallback, useEffect, useState } from "react";
import { KeyRound, Plus, RefreshCw } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import type { APIToken } from "../lib/types";

// Scope labels are coarse on purpose: a per-endpoint matrix would drift from the
// handlers, so the UI shows the capabilities a caller either needs or does not.
// The label itself comes from the dictionary so an English UI lists them in English.
function scopeLabel(scope: string, t: (key: string) => string) {
  return t(`token.scope.${scope}`);
}

export function APITokenManager({
  onError,
}: {
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [tokens, setTokens] = useState<APIToken[]>([]);
  const [knownScopes, setKnownScopes] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [adding, setAdding] = useState(false);
  const [form, setForm] = useState({ name: "", scopes: ["read"], days: 0 });
  // The secret exists only in this state and is never fetched again.
  const [secret, setSecret] = useState("");

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const page = await api.apiTokens();
      setTokens(page.items);
      setKnownScopes(page.scopes);
    } catch (error) {
      onError(error instanceof Error ? error.message : t("token.loadFailed"));
    } finally {
      setLoading(false);
    }
  }, [onError, t]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const run = async (action: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await action();
      await refresh();
    } catch (error) {
      onError(error instanceof Error ? error.message : t("token.actionFailed"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="settings-card">
      <div className="settings-card-head">
        <div className="context-icon violet">
          <KeyRound size={16} />
        </div>
        <div>
          <h2>{t("token.title")}</h2>
          <p>{t("token.subtitle")}</p>
        </div>
        <button
          className="icon-button"
          aria-label={t("token.refresh")}
          onClick={() => void refresh()}
          disabled={busy}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {secret && (
        <div className="token-secret" role="status">
          <p>{t("token.secretOnce")}</p>
          <code>{secret}</code>
          <button className="text-button" onClick={() => setSecret("")}>
            {t("token.secretSaved")}
          </button>
        </div>
      )}
      {loading ? (
        <p className="field-hint">{t("token.loading")}</p>
      ) : tokens.length === 0 ? (
        <p className="field-hint">{t("token.empty")}</p>
      ) : (
        <ul className="mcp-list">
          {tokens.map((token) => (
            <li key={token.id}>
              <div className="mcp-copy">
                <b>{token.name}</b>
                <span className="mcp-transport">
                  {token.revoked_at ? t("token.revoked") : t("token.active")}
                </span>
                <p>
                  {token.scopes
                    .map((scope) => scopeLabel(scope, t))
                    .join(" · ")}
                </p>
                {token.conversation_id && (
                  <p>
                    {t("token.conversationOnly", {
                      id: token.conversation_id.slice(0, 8),
                    })}
                  </p>
                )}
                {token.expires_at && (
                  <p>
                    {t("token.expires", {
                      date: token.expires_at.slice(0, 10),
                    })}
                  </p>
                )}
              </div>
              {!token.revoked_at && (
                <button
                  className="text-button danger-text"
                  disabled={busy}
                  onClick={() => {
                    if (
                      !window.confirm(
                        t("token.revokeConfirm", { name: token.name }),
                      )
                    )
                      return;
                    void run(() =>
                      api.revokeAPIToken(token.id, token.revision),
                    );
                  }}
                >
                  {t("token.revoke")}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      {adding ? (
        <form
          className="knowledge-form"
          onSubmit={(event) => {
            event.preventDefault();
            void run(async () => {
              const created = await api.createAPIToken({
                name: form.name.trim(),
                scopes: form.scopes,
                ...(form.days > 0 ? { expires_in_days: form.days } : {}),
              });
              setSecret(created.secret);
              setForm({ name: "", scopes: ["read"], days: 0 });
              setAdding(false);
            });
          }}
        >
          <label htmlFor="token-name">{t("token.nameLabel")}</label>
          <input
            id="token-name"
            required
            maxLength={80}
            value={form.name}
            onChange={(event) =>
              setForm((current) => ({ ...current, name: event.target.value }))
            }
          />
          <fieldset className="token-scopes">
            <legend>{t("token.scopesLabel")}</legend>
            {knownScopes.map((scope) => (
              <label key={scope}>
                <input
                  type="checkbox"
                  checked={form.scopes.includes(scope)}
                  onChange={(event) =>
                    setForm((current) => ({
                      ...current,
                      scopes: event.target.checked
                        ? [...current.scopes, scope]
                        : current.scopes.filter((item) => item !== scope),
                    }))
                  }
                />
                {scopeLabel(scope, t)}
              </label>
            ))}
          </fieldset>
          <label htmlFor="token-days">{t("token.daysLabel")}</label>
          <input
            id="token-days"
            type="number"
            min={0}
            max={365}
            value={form.days}
            onChange={(event) =>
              setForm((current) => ({
                ...current,
                days: Number(event.target.value),
              }))
            }
          />
          <div className="mcp-form-actions">
            <button
              className="secondary-button"
              type="button"
              disabled={busy}
              onClick={() => setAdding(false)}
            >
              {t("token.cancel")}
            </button>
            <button
              className="primary-button"
              type="submit"
              disabled={busy || !form.name.trim() || form.scopes.length === 0}
            >
              {t("token.createSubmit")}
            </button>
          </div>
        </form>
      ) : (
        <button
          className="secondary-button"
          onClick={() => setAdding(true)}
          disabled={busy}
        >
          <Plus size={14} /> {t("token.create")}
        </button>
      )}
    </section>
  );
}
