import { useCallback, useEffect, useState } from "react";
import { KeyRound, Plus, RefreshCw } from "lucide-react";
import { api } from "../lib/api";
import type { APIToken } from "../lib/types";

// Scope labels are coarse on purpose: a per-endpoint matrix would drift from the
// handlers, so the UI shows the capabilities a caller either needs or does not.
const scopeLabels: Record<string, string> = {
  read: "读取会话与消息",
  send: "发送消息并触发运行",
  manage: "管理 Agent、小组、目标与记忆",
  inbox: "读取人工收件箱",
  usage: "读取用量",
  knowledge: "读取小组知识与治理",
};

export function APITokenManager({
  onError,
}: {
  onError: (message: string) => void;
}) {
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
      onError(error instanceof Error ? error.message : "无法载入访问令牌");
    } finally {
      setLoading(false);
    }
  }, [onError]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const run = async (action: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await action();
      await refresh();
    } catch (error) {
      onError(error instanceof Error ? error.message : "操作失败");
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
          <h2>访问令牌</h2>
          <p>供本机脚本或其他 Agent 调用；密钥只显示一次，之后只存哈希</p>
        </div>
        <button
          className="icon-button"
          aria-label="刷新访问令牌"
          onClick={() => void refresh()}
          disabled={busy}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {secret && (
        <div className="token-secret" role="status">
          <p>这是唯一一次显示。关闭后无法再次查看：</p>
          <code>{secret}</code>
          <button className="text-button" onClick={() => setSecret("")}>
            我已保存，关闭
          </button>
        </div>
      )}
      {loading ? (
        <p className="field-hint">正在读取令牌…</p>
      ) : tokens.length === 0 ? (
        <p className="field-hint">还没有访问令牌。</p>
      ) : (
        <ul className="mcp-list">
          {tokens.map((token) => (
            <li key={token.id}>
              <div className="mcp-copy">
                <b>{token.name}</b>
                <span className="mcp-transport">
                  {token.revoked_at ? "已撤销" : "有效"}
                </span>
                <p>
                  {token.scopes
                    .map((scope) => scopeLabels[scope] ?? scope)
                    .join(" · ")}
                </p>
                {token.conversation_id && (
                  <p>仅限会话 {token.conversation_id.slice(0, 8)}</p>
                )}
                {token.expires_at && (
                  <p>到期 {token.expires_at.slice(0, 10)}</p>
                )}
              </div>
              {!token.revoked_at && (
                <button
                  className="text-button danger-text"
                  disabled={busy}
                  onClick={() => {
                    if (
                      !window.confirm(
                        `撤销令牌 ${token.name}？调用方会立即失效。`,
                      )
                    )
                      return;
                    void run(() =>
                      api.revokeAPIToken(token.id, token.revision),
                    );
                  }}
                >
                  撤销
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
          <label htmlFor="token-name">名称</label>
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
            <legend>权限</legend>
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
                {scopeLabels[scope] ?? scope}
              </label>
            ))}
          </fieldset>
          <label htmlFor="token-days">有效天数（0 表示不过期）</label>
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
              取消
            </button>
            <button
              className="primary-button"
              type="submit"
              disabled={busy || !form.name.trim() || form.scopes.length === 0}
            >
              创建
            </button>
          </div>
        </form>
      ) : (
        <button
          className="secondary-button"
          onClick={() => setAdding(true)}
          disabled={busy}
        >
          <Plus size={14} /> 创建访问令牌
        </button>
      )}
    </section>
  );
}
