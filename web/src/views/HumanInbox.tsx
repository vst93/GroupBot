import { useCallback, useEffect, useState } from "react";
import { ArrowRight, Ban, CircleAlert, Inbox, RotateCcw } from "lucide-react";
import { api } from "../lib/api";
import type { HumanInboxItem } from "../lib/types";

const labels: Record<HumanInboxItem["kind"], string> = {
  approval: "审批",
  artifact: "成果审核",
  task: "任务复核",
  goal: "目标暂停",
  job: "调度恢复",
  memory: "记忆候选",
};

export function HumanInbox({
  onError,
  onOpenItem,
}: {
  onError: (message: string) => void;
  onOpenItem: (item: HumanInboxItem) => void;
}) {
  const [items, setItems] = useState<HumanInboxItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [acting, setActing] = useState<string | null>(null);
  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      setItems(await api.humanInbox());
    } catch (error) {
      onError(error instanceof Error ? error.message : "无法载入人工收件箱");
    } finally {
      setLoading(false);
    }
  }, [onError]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  const resolveTask = async (
    item: HumanInboxItem,
    action: "reset" | "cancel",
  ) => {
    if (action === "cancel" && !window.confirm("取消这个待复核任务？")) return;
    setActing(`${item.kind}:${item.id}`);
    try {
      await api.resolveTask(item.id, action);
      await refresh();
    } catch (error) {
      onError(error instanceof Error ? error.message : "任务恢复操作失败");
    } finally {
      setActing(null);
    }
  };
  const resolveJob = async (item: HumanInboxItem) => {
    setActing(`${item.kind}:${item.id}`);
    try {
      await api.resolveExpiredJob({ id: item.id, fence: item.fence ?? 0 });
      await refresh();
    } catch (error) {
      onError(error instanceof Error ? error.message : "调度核对失败");
    } finally {
      setActing(null);
    }
  };

  return (
    <div className="section-overlay">
      <div className="section-intro">
        <div>
          <p className="eyebrow">OWNER REVIEW QUEUE</p>
          <h2>人工收件箱</h2>
          <p>
            集中查看暂停目标、成果、审批和需要核对的后台工作；不展示原始工具参数。
          </p>
        </div>
        <button className="secondary-button" onClick={() => void refresh()}>
          刷新
        </button>
      </div>
      {loading ? (
        <div className="empty-state">正在读取待处理事项…</div>
      ) : items.length === 0 ? (
        <div className="empty-state">
          <Inbox size={22} />
          <h3>暂时没有待处理事项</h3>
          <p>规则监督不会在空闲时制造模型调用。</p>
        </div>
      ) : (
        <div className="entity-grid human-inbox-grid">
          {items.map((item) => (
            <article
              className="entity-card human-inbox-item"
              key={`${item.kind}:${item.id}`}
            >
              <div className="entity-avatar group-entity-avatar">
                {item.kind === "goal" ? (
                  <CircleAlert size={18} />
                ) : (
                  <Inbox size={18} />
                )}
              </div>
              <div className="entity-copy">
                <span className="inbox-kind">{labels[item.kind]}</span>
                <h3>{item.title}</h3>
                <p>
                  {item.group_name} ·{" "}
                  {item.kind === "memory" ? "待你确认" : item.status}
                </p>
              </div>
              <div className="entity-action-row">
                {item.kind === "task" && item.status === "needs_review" && (
                  <>
                    <button
                      className="secondary-button"
                      disabled={acting === `${item.kind}:${item.id}`}
                      onClick={() => void resolveTask(item, "reset")}
                    >
                      <RotateCcw size={14} /> 重置
                    </button>
                    <button
                      className="text-button danger-text"
                      disabled={acting === `${item.kind}:${item.id}`}
                      onClick={() => void resolveTask(item, "cancel")}
                    >
                      <Ban size={14} /> 取消
                    </button>
                  </>
                )}
                {item.kind === "job" &&
                  item.status === "interrupted" &&
                  item.error_code === "lease_expired" && (
                    <button
                      className="secondary-button"
                      disabled={acting === `${item.kind}:${item.id}`}
                      onClick={() => void resolveJob(item)}
                    >
                      <RotateCcw size={14} /> 核对并恢复
                    </button>
                  )}
                <button
                  className="secondary-button"
                  onClick={() => onOpenItem(item)}
                >
                  {item.kind === "task"
                    ? "查看任务"
                    : item.kind === "goal"
                      ? "查看目标"
                      : item.kind === "job"
                        ? "核对调度"
                        : item.kind === "memory"
                          ? "审核记忆"
                          : "打开审核"}
                  <ArrowRight size={14} />
                </button>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
