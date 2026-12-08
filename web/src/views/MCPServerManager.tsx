import { useCallback, useEffect, useState } from "react";
import { Plug, Plus, RefreshCw, Trash2 } from "lucide-react";
import { api } from "../lib/api";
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
      onError(error instanceof Error ? error.message : "无法载入 MCP 服务");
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
        <div className="context-icon blue">
          <Plug size={16} />
        </div>
        <div>
          <h2>MCP 服务</h2>
          <p>
            登记后由 Agent 的 Pi 会话加载；凭证只写 ${"{"}ENV{"}"} 引用
          </p>
        </div>
        <button
          className="icon-button"
          aria-label="刷新 MCP 服务"
          onClick={() => void refresh()}
          disabled={busy}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {loading ? (
        <p className="field-hint">正在读取 MCP 服务…</p>
      ) : servers.length === 0 ? (
        <p className="field-hint">
          还没有登记服务。也可以继续使用 Profile 自身 mcp.json 里的服务。
        </p>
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
                  <span>{server.enabled ? "已启用" : "已停用"}</span>
                </label>
                <button
                  className="text-button danger-text"
                  aria-label={`删除 ${server.name}`}
                  disabled={busy}
                  onClick={() => {
                    if (!window.confirm(`删除 MCP 服务 ${server.name}？`))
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
          <label htmlFor="mcp-name">名称（字母、数字、下划线、连字符）</label>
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
          <label htmlFor="mcp-transport">传输</label>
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
            <option value="http">HTTP（远程）</option>
            <option value="stdio">stdio（本机可执行文件）</option>
          </select>
          <label htmlFor="mcp-target">
            {form.transport === "http" ? "服务 URL" : "可执行文件绝对路径"}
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
              <label htmlFor="mcp-args">参数（每行一个）</label>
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
              <label htmlFor="mcp-auth">Authorization 头（可选）</label>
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
              <p className="field-hint">
                只能填 ${"{ENV}"} 引用；直接写 token
                会被服务端拒绝，避免凭证进入数据库备份。
              </p>
            </>
          )}
          <label htmlFor="mcp-description">描述（可选）</label>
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
              取消
            </button>
            <button
              className="primary-button"
              type="submit"
              disabled={busy || !form.name.trim() || !form.target.trim()}
            >
              保存
            </button>
          </div>
        </form>
      ) : (
        <button
          className="secondary-button"
          onClick={() => setAdding(true)}
          disabled={busy}
        >
          <Plus size={14} /> 登记 MCP 服务
        </button>
      )}
    </section>
  );
}
