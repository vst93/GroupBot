import { useCallback, useEffect, useState } from "react";
import { Plug, Plus, RefreshCw, Trash2 } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import type { MCPServer } from "../lib/types";

// Owner-facing MCP registration. The point is to stop requiring a hand-edit of
// mcp.json on the server host just to add or disable a server. Credentials are
// never typed here: an auth header must be an ${ENV} reference, which the server
// also enforces.
export function MCPServerManager({
  onError,
}: {
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [servers, setServers] = useState<MCPServer[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [adding, setAdding] = useState(false);
  const [form, setForm] = useState({
    name: "",
    transport: "http" as "http" | "stdio",
    target: "",
    args: "",
    authHeader: "",
    description: "",
  });

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      setServers(await api.mcpServers());
    } catch (error) {
      onError(error instanceof Error ? error.message : t("mcp.loadFailed"));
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
      onError(error instanceof Error ? error.message : t("mcp.actionFailed"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="settings-card">
      <div className="settings-card-head">
        <div className="context-icon blue">
          <Plug size={16} />
        </div>
        <div>
          <h2>{t("mcp.title")}</h2>
          <p>{t("mcp.subtitle")}</p>
        </div>
        <button
          className="icon-button"
          aria-label={t("mcp.refresh")}
          onClick={() => void refresh()}
          disabled={busy}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {loading ? (
        <p className="field-hint">{t("mcp.loading")}</p>
      ) : servers.length === 0 ? (
        <p className="field-hint">{t("mcp.empty")}</p>
      ) : (
        <ul className="mcp-list">
          {servers.map((server) => (
            <li key={server.id}>
              <div className="mcp-copy">
                <b>{server.name}</b>
                <span className="mcp-transport">{server.transport}</span>
                <code>{server.target}</code>
                {server.description && <p>{server.description}</p>}
              </div>
              <div className="mcp-actions">
                <label className="mcp-toggle">
                  <input
                    type="checkbox"
                    checked={server.enabled}
                    disabled={busy}
                    onChange={(event) =>
                      void run(() =>
                        api.updateMCPServer(server.id, {
                          expected_revision: server.revision,
                          enabled: event.target.checked,
                        }),
                      )
                    }
                  />
                  <span>
                    {server.enabled ? t("mcp.enabled") : t("mcp.disabled")}
                  </span>
                </label>
                <button
                  className="text-button danger-text"
                  aria-label={t("mcp.delete", { name: server.name })}
                  disabled={busy}
                  onClick={() => {
                    if (
                      !window.confirm(
                        t("mcp.deleteConfirm", { name: server.name }),
                      )
                    )
                      return;
                    void run(() =>
                      api.deleteMCPServer(server.id, server.revision),
                    );
                  }}
                >
                  <Trash2 size={13} />
                </button>
              </div>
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
              await api.createMCPServer({
                name: form.name.trim(),
                transport: form.transport,
                target: form.target.trim(),
                ...(form.transport === "stdio"
                  ? {
                      args: form.args
                        .split("\n")
                        .map((line) => line.trim())
                        .filter(Boolean),
                    }
                  : form.authHeader.trim()
                    ? { headers: { Authorization: form.authHeader.trim() } }
                    : {}),
                ...(form.description.trim()
                  ? { description: form.description.trim() }
                  : {}),
              });
              setForm({
                name: "",
                transport: "http",
                target: "",
                args: "",
                authHeader: "",
                description: "",
              });
              setAdding(false);
            });
          }}
        >
          <label htmlFor="mcp-name">{t("mcp.nameLabel")}</label>
          <input
            id="mcp-name"
            required
            maxLength={64}
            pattern="[A-Za-z0-9_\-]+"
            value={form.name}
            onChange={(event) =>
              setForm((current) => ({ ...current, name: event.target.value }))
            }
          />
          <label htmlFor="mcp-transport">{t("mcp.transportLabel")}</label>
          <select
            id="mcp-transport"
            value={form.transport}
            onChange={(event) =>
              setForm((current) => ({
                ...current,
                transport: event.target.value as "http" | "stdio",
              }))
            }
          >
            <option value="http">{t("mcp.transportHttp")}</option>
            <option value="stdio">{t("mcp.transportStdio")}</option>
          </select>
          <label htmlFor="mcp-target">
            {form.transport === "http"
              ? t("mcp.targetUrl")
              : t("mcp.targetBinary")}
          </label>
          <input
            id="mcp-target"
            required
            spellCheck={false}
            value={form.target}
            onChange={(event) =>
              setForm((current) => ({ ...current, target: event.target.value }))
            }
            placeholder={
              form.transport === "http"
                ? "https://example.com/mcp"
                : "/usr/local/bin/mcp-server"
            }
          />
          {form.transport === "stdio" ? (
            <>
              <label htmlFor="mcp-args">{t("mcp.argsLabel")}</label>
              <textarea
                id="mcp-args"
                rows={2}
                value={form.args}
                onChange={(event) =>
                  setForm((current) => ({
                    ...current,
                    args: event.target.value,
                  }))
                }
              />
            </>
          ) : (
            <>
              <label htmlFor="mcp-auth">{t("mcp.authLabel")}</label>
              <input
                id="mcp-auth"
                spellCheck={false}
                value={form.authHeader}
                onChange={(event) =>
                  setForm((current) => ({
                    ...current,
                    authHeader: event.target.value,
                  }))
                }
                placeholder="Bearer ${DOCS_TOKEN}"
              />
              <p className="field-hint">{t("mcp.authHint")}</p>
            </>
          )}
          <label htmlFor="mcp-description">{t("mcp.descriptionLabel")}</label>
          <input
            id="mcp-description"
            maxLength={500}
            value={form.description}
            onChange={(event) =>
              setForm((current) => ({
                ...current,
                description: event.target.value,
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
              {t("mcp.cancel")}
            </button>
            <button
              className="primary-button"
              type="submit"
              disabled={busy || !form.name.trim() || !form.target.trim()}
            >
              {t("mcp.save")}
            </button>
          </div>
        </form>
      ) : (
        <button
          className="secondary-button"
          onClick={() => setAdding(true)}
          disabled={busy}
        >
          <Plus size={14} /> {t("mcp.create")}
        </button>
      )}
    </section>
  );
}
