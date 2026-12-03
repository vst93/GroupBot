import { RefreshCw } from "lucide-react";
import type { NativeHistoryItem } from "../lib/types";

const labels: Record<string, string> = {
  "run.queued": "已排队",
  "run.started": "已开始",
  "run.delta": "输出更新",
  "run.completed": "已完成",
  "run.failed": "已失败",
  "run.cancelled": "已取消",
  "run.interrupted": "已中断 · 需核对",
  "native.session": "会话状态更新",
  "native.profile_changed": "Profile 已变更",
};

export function NativeHistoryPanel({
  items,
  loading,
  error,
  hasMore,
  onRefresh,
  onMore,
}: {
  items: NativeHistoryItem[];
  loading: boolean;
  error: string;
  hasMore: boolean;
  onRefresh: () => void;
  onMore: () => void;
}) {
  return (
    <section className="native-history-panel" aria-label="原生运行历史">
      <div className="native-history-heading">
        <div>
          <strong>原生运行历史</strong>
          <span>仅显示 GroupBot 的运行与状态投影</span>
        </div>
        <button
          className="icon-button"
          aria-label="刷新原生运行历史"
          onClick={onRefresh}
          disabled={loading}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      <p className="native-history-boundary">
        Pi/ACP 的模型 transcript 由原生 Agent
        持有；此处不读取、不重放，也不把历史回灌给模型。
      </p>
      {error ? (
        <p className="native-error" role="alert">
          {error}
        </p>
      ) : loading && items.length === 0 ? (
        <p role="status">正在读取运行历史…</p>
      ) : items.length === 0 ? (
        <p>暂无 GroupBot 运行记录。</p>
      ) : (
        <ol className="native-history-list">
          {items.map((item) => (
            <li key={item.cursor}>
              <span>{labels[item.type] ?? item.type}</span>
              <span>{item.status ?? item.error_code ?? "已记录"}</span>
              <time dateTime={item.occurred_at}>
                {new Date(item.occurred_at).toLocaleTimeString("zh-CN", {
                  hour: "2-digit",
                  minute: "2-digit",
                })}
              </time>
            </li>
          ))}
        </ol>
      )}
      {hasMore && (
        <button
          className="text-button native-history-more"
          onClick={onMore}
          disabled={loading}
        >
          {loading ? "正在读取…" : "读取更早记录"}
        </button>
      )}
    </section>
  );
}
