import { useCallback, useEffect, useState } from "react";
import { Bot, CalendarClock, Users } from "lucide-react";
import { api } from "../lib/api";
import type { Agent, Group, ScheduledTask } from "../lib/types";
import { nativeRequestError } from "./NativeChat";

// Scheduled work is a system capability, so it also gets a workspace-level view
// showing every schedule regardless of whether it targets a Group or an Agent.
export function ScheduleOverview({
  groups,
  agents,
  onError,
}: {
  groups: Group[];
  agents: Agent[];
  onError: (message: string) => void;
}) {
  const [items, setItems] = useState<ScheduledTask[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [pending, setPending] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setItems(await api.schedules());
      setError("");
    } catch (e) {
      const message = nativeRequestError(e);
      setError(message);
      onError(message);
    } finally {
      setLoading(false);
    }
  }, [onError]);

  useEffect(() => {
    void load();
  }, [load]);

  const toggle = async (item: ScheduledTask) => {
    setPending(item.id);
    setError("");
    try {
      await api.updateSchedule(item.id, {
        enabled: !item.enabled,
        expected_revision: item.revision,
      });
      await load();
    } catch (e) {
      const message = nativeRequestError(e);
      setError(message);
      onError(message);
    } finally {
      setPending("");
    }
  };

  const targetName = (item: ScheduledTask) =>
    item.scope === "agent"
      ? (agents.find((a) => a.id === item.agent_id)?.name ?? "已归档 Agent")
      : (groups.find((g) => g.id === item.group_id)?.name ?? "已归档小组");

  const intervalLabel = (minutes: number) =>
    minutes % 1440 === 0
      ? `每 ${minutes / 1440} 天`
      : minutes % 60 === 0
        ? `每 ${minutes / 60} 小时`
        : `每 ${minutes} 分钟`;

  const groupCount = items.filter((i) => i.scope === "group").length;
  const agentCount = items.filter((i) => i.scope === "agent").length;

  return (
    <>
      <div className="section-intro">
        <div>
          <h2>定时任务</h2>
          <p>
            按固定间隔派发工作。每个定时任务挂在某个小组或某个 Agent
            上；到点会生成一次普通运行，仍受自治、预算与归属约束。
          </p>
        </div>
        <button className="secondary-button" onClick={() => void load()}>
          刷新
        </button>
      </div>
      {items.length > 0 && (
        <div className="schedule-summary">
          <span>
            <Users size={14} /> {groupCount} 个小组任务
          </span>
          <span>
            <Bot size={14} /> {agentCount} 个 Agent 任务
          </span>
          <span>
            <CalendarClock size={14} />{" "}
            {items.filter((i) => i.enabled).length} 个启用中
          </span>
        </div>
      )}
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {loading && items.length === 0 ? (
        <p className="context-muted">正在读取定时任务…</p>
      ) : items.length === 0 ? (
        <div className="management-empty">
          <CalendarClock size={24} />
          <b>还没有定时任务</b>
          <span>
            在小组管理的「定时」分页，或 Agent 配置里为它创建定时任务。
          </span>
        </div>
      ) : (
        <ul className="schedule-list">
          {items.map((item) => (
            <li key={item.id} className={item.enabled ? "" : "schedule-off"}>
              <span className="schedule-icon">
                {item.scope === "agent" ? (
                  <Bot size={15} />
                ) : (
                  <Users size={15} />
                )}
              </span>
              <div className="schedule-copy">
                <b>{item.name}</b>
                <small>
                  {targetName(item)} · {intervalLabel(item.interval_minutes)} ·{" "}
                  {item.enabled
                    ? `下次 ${new Date(item.next_run_at).toLocaleString("zh-CN")}`
                    : "已暂停"}
                  {item.created_by !== "owner" ? " · 由 Agent 创建" : ""}
                </small>
                <p>{item.prompt}</p>
              </div>
              <button
                className="text-button"
                disabled={pending === item.id}
                onClick={() => void toggle(item)}
              >
                {item.enabled ? "暂停" : "启用"}
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
