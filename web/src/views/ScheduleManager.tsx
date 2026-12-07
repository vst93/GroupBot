import { useCallback, useEffect, useState } from "react";
import { CalendarClock, Play, Plus, Trash2 } from "lucide-react";
import { api } from "../lib/api";
import type { Agent, Group, Member, ScheduledTask } from "../lib/types";
import { nativeRequestError } from "./NativeChat";

// Recurring work is a time dimension on the existing scheduler: each firing
// becomes an ordinary job, so autonomy, budget and attribution gates still
// apply. The form only chooses when, not whether those gates exist.
export function ScheduleManager({
  group,
  agent,
  onError,
}: {
  // Exactly one target: a Group schedule or an Agent's private schedule.
  group?: Group;
  agent?: Agent;
  onError: (message: string) => void;
}) {
  const scope: "group" | "agent" = group ? "group" : "agent";
  const targetName = group?.name ?? agent?.name ?? "";
  const [items, setItems] = useState<ScheduledTask[]>([]);
  const [members, setMembers] = useState<Member[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [creating, setCreating] = useState(false);
  const [pending, setPending] = useState("");
  const [name, setName] = useState("");
  const [prompt, setPrompt] = useState("");
  const [interval, setInterval] = useState(60);
  const [agentID, setAgentID] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const next = await api.schedules(
        group ? { group: group.id } : { agent: agent?.id },
      );
      // Members are only meaningful for a Group schedule; an Agent schedule
      // always runs as that Agent.
      const nextMembers = group ? await api.members(group.id) : [];
      setItems(next);
      setMembers(nextMembers.filter((m) => !m.archived));
      setError("");
    } catch (e) {
      const message = nativeRequestError(e);
      setError(message);
      onError(message);
    } finally {
      setLoading(false);
    }
  }, [group, agent, onError]);

  useEffect(() => {
    void load();
  }, [load]);

  const create = async (event: React.FormEvent) => {
    event.preventDefault();
    setPending("create");
    setError("");
    try {
      await api.createSchedule({
        name: name.trim(),
        scope,
        ...(group ? { group_id: group.id } : {}),
        ...(agent ? { agent_id: agent.id } : {}),
        prompt: prompt.trim(),
        interval_minutes: interval,
        ...(group && agentID ? { agent_id: agentID } : {}),
      });
      setName("");
      setPrompt("");
      setCreating(false);
      await load();
    } catch (e) {
      const message = nativeRequestError(e);
      setError(message);
      onError(message);
    } finally {
      setPending("");
    }
  };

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

  const remove = async (item: ScheduledTask) => {
    if (!window.confirm(`删除定时任务「${item.name}」？已产生的运行记录会保留。`))
      return;
    setPending(item.id);
    try {
      await api.deleteSchedule(item.id);
      await load();
    } catch (e) {
      const message = nativeRequestError(e);
      setError(message);
      onError(message);
    } finally {
      setPending("");
    }
  };

  const intervalLabel = (minutes: number) =>
    minutes % 1440 === 0
      ? `每 ${minutes / 1440} 天`
      : minutes % 60 === 0
        ? `每 ${minutes / 60} 小时`
        : `每 ${minutes} 分钟`;

  return (
    <section className="schedule-manager" aria-label={`${targetName} 定时任务`}>
      <div className="schedule-heading">
        <div>
          <h3>定时任务</h3>
          <p>
            {group
              ? "按固定间隔向本组派发工作。每次触发都会成为普通调度作业，仍受自治开关、预算与归属门禁约束。"
              : "按固定间隔在该 Agent 的私聊里发起一次工作，不需要小组成员关系。"}
          </p>
        </div>
        <button
          className="secondary-button"
          onClick={() => setCreating((value) => !value)}
          aria-expanded={creating}
        >
          <Plus size={14} /> 新建定时任务
        </button>
      </div>
      {creating && (
        <form className="schedule-form" onSubmit={create}>
          <label htmlFor="schedule-name">名称</label>
          <input
            id="schedule-name"
            required
            maxLength={120}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <label htmlFor="schedule-prompt">每次执行的指令</label>
          <textarea
            id="schedule-prompt"
            required
            rows={3}
            maxLength={8000}
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
          />
          <label htmlFor="schedule-interval">间隔（分钟）</label>
          <input
            id="schedule-interval"
            type="number"
            min={5}
            max={43200}
            required
            value={interval}
            onChange={(e) => setInterval(Number(e.target.value))}
          />
          {group && (
            <>
              <label htmlFor="schedule-agent">执行成员（可选）</label>
              <select
                id="schedule-agent"
                value={agentID}
                onChange={(e) => setAgentID(e.target.value)}
              >
                <option value="">由小组负责人执行</option>
                {members.map((member) => (
                  <option key={member.agent_id} value={member.agent_id}>
                    {member.name}
                  </option>
                ))}
              </select>
              <p className="field-hint">
                原生小组还需在小组设置里开启自治，并让任务归属某个 Goal 或
                Task，否则触发时会被门禁拒绝。
              </p>
            </>
          )}
          <div className="schedule-form-actions">
            <button
              className="secondary-button"
              type="button"
              onClick={() => setCreating(false)}
              disabled={pending === "create"}
            >
              取消
            </button>
            <button
              className="primary-button"
              type="submit"
              disabled={pending === "create"}
            >
              {pending === "create" ? "创建中…" : "创建"}
            </button>
          </div>
        </form>
      )}
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {loading && items.length === 0 ? (
        <p className="context-muted">正在读取定时任务…</p>
      ) : items.length === 0 ? (
        <p className="context-muted">
          尚无定时任务。创建后，到点会向本组派发一次工作。
        </p>
      ) : (
        <ul className="schedule-list">
          {items.map((item) => (
            <li key={item.id} className={item.enabled ? "" : "schedule-off"}>
              <span className="schedule-icon">
                <CalendarClock size={15} />
              </span>
              <div className="schedule-copy">
                <b>{item.name}</b>
                <small>
                  {intervalLabel(item.interval_minutes)} ·{" "}
                  {item.enabled
                    ? `下次 ${new Date(item.next_run_at).toLocaleString("zh-CN")}`
                    : "已暂停"}
                  {item.scope === "agent" ? " · Agent 私聊" : ""}
                  {item.created_by !== "owner" ? " · 由 Agent 创建" : ""}
                </small>
                <p>{item.prompt}</p>
              </div>
              <button
                className="text-button"
                disabled={pending === item.id}
                onClick={() => void toggle(item)}
              >
                <Play size={12} /> {item.enabled ? "暂停" : "启用"}
              </button>
              <button
                className="icon-button"
                aria-label={`删除定时任务 ${item.name}`}
                disabled={pending === item.id}
                onClick={() => void remove(item)}
              >
                <Trash2 size={14} />
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
