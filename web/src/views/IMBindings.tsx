import { useCallback, useEffect, useState } from "react";
import { MessagesSquare, Plus, RefreshCw } from "lucide-react";
import { api } from "../lib/api";
import type { Group, IMBinding } from "../lib/types";

// Platforms are a closed set because each needs its own callback secret on the
// server. Listing only what the server can verify keeps the UI from offering a
// binding that could never receive a verified event.
const platforms = [
  { id: "feishu", label: "飞书" },
  { id: "dingtalk", label: "钉钉" },
  { id: "telegram", label: "Telegram" },
];

export function IMBindings({
  group,
  onError,
}: {
  group: Group;
  onError: (message: string) => void;
}) {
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
      onError(error instanceof Error ? error.message : "无法载入 IM 绑定");
    } finally {
      setLoading(false);
    }
  }, [group.id, onError]);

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
          <MessagesSquare size={16} />
        </div>
        <div>
          <h2>IM 绑定</h2>
          <p>把外部聊天接到这个小组；回调密钥只存在服务端配置</p>
        </div>
        <button
          className="icon-button"
          aria-label="刷新 IM 绑定"
          onClick={() => void refresh()}
          disabled={busy}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {loading ? (
        <p className="field-hint">正在读取绑定…</p>
      ) : bindings.length === 0 ? (
        <p className="field-hint">
          还没有绑定。绑定后该聊天的消息会进入小组主会话。
        </p>
      ) : (
        <ul className="mcp-list">
          {bindings.map((binding) => (
            <li key={binding.id}>
              <div className="mcp-copy">
                <b>{platformLabel(binding.platform)}</b>
                <code>{binding.chat_id}</code>
                <span
                  className={`memory-state ${binding.status === "active" ? "active" : "archived"}`}
                >
                  {binding.status === "active" ? "已启用" : "已撤销"}
                </span>
              </div>
              {binding.status === "active" && (
                <button
                  className="text-button danger-text"
                  disabled={busy}
                  onClick={() => {
                    if (
                      !window.confirm(
                        "撤销这个绑定？之后该聊天的消息不再进入小组。",
                      )
                    )
                      return;
                    void run(() =>
                      api.revokeIMBinding(binding.id, binding.revision),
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
        <label htmlFor="im-platform">平台</label>
        <select
          id="im-platform"
          value={platform}
          onChange={(event) => setPlatform(event.target.value)}
        >
          {platforms.map((item) => (
            <option key={item.id} value={item.id}>
              {item.label}
            </option>
          ))}
        </select>
        <label htmlFor="im-chat">会话 ID</label>
        <input
          id="im-chat"
          required
          spellCheck={false}
          value={chatId}
          onChange={(event) => setChatId(event.target.value)}
          placeholder={platform === "telegram" ? "-1001234567890" : "oc_xxx"}
        />
        <p className="field-hint">
          一个外部聊天只能绑定一个小组。回调地址为
          <code> /api/v1/integrations/im/{platform}/webhook</code>
          ，签名密钥需在服务端环境变量中配置；未配置的平台会拒绝所有回调。
        </p>
        <button
          className="secondary-button"
          type="submit"
          disabled={busy || !chatId.trim()}
        >
          <Plus size={14} /> 绑定
        </button>
      </form>
    </section>
  );
}

function platformLabel(id: string) {
  return platforms.find((item) => item.id === id)?.label ?? id;
}
