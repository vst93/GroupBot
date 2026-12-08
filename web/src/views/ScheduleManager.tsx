import { useCallback, useEffect, useState } from "react";
import { CalendarClock, Play, Plus, Trash2 } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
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
  const { t, locale } = usePreferences();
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
      const message = nativeRequestError(e, t);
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
    if (!window.confirm(t("schedule.deleteConfirm", { name: item.name })))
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
      ? t("schedule.everyDays", { count: minutes / 1440 })
      : minutes % 60 === 0
        ? t("schedule.everyHours", { count: minutes / 60 })
        : t("schedule.everyMinutes", { count: minutes });

  return (
    <section
      className="schedule-manager"
      aria-label={t("schedule.managerAria", { target: targetName })}
    >
      <div className="schedule-heading">
        <div>
          <h3>{t("schedule.title")}</h3>
          <p>{group ? t("schedule.groupIntro") : t("schedule.agentIntro")}</p>
        </div>
        <button
          className="secondary-button"
          onClick={() => setCreating((value) => !value)}
          aria-expanded={creating}
        >
          <Plus size={14} /> {t("schedule.newSchedule")}
        </button>
      </div>
      {creating && (
        <form className="schedule-form" onSubmit={create}>
          <label htmlFor="schedule-name">{t("schedule.nameLabel")}</label>
          <input
            id="schedule-name"
            required
            maxLength={120}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <label htmlFor="schedule-prompt">{t("schedule.promptLabel")}</label>
          <textarea
            id="schedule-prompt"
            required
            rows={3}
            maxLength={8000}
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
          />
          <label htmlFor="schedule-interval">
            {t("schedule.intervalLabel")}
          </label>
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
              <label htmlFor="schedule-agent">
                {t("schedule.memberLabel")}
              </label>
              <select
                id="schedule-agent"
                value={agentID}
                onChange={(e) => setAgentID(e.target.value)}
              >
                <option value="">{t("schedule.leaderRuns")}</option>
                {members.map((member) => (
                  <option key={member.agent_id} value={member.agent_id}>
                    {member.name}
                  </option>
                ))}
              </select>
              <p className="field-hint">{t("schedule.gateHint")}</p>
            </>
          )}
          <div className="schedule-form-actions">
            <button
              className="secondary-button"
              type="button"
              onClick={() => setCreating(false)}
              disabled={pending === "create"}
            >
              {t("schedule.cancel")}
            </button>
            <button
              className="primary-button"
              type="submit"
              disabled={pending === "create"}
            >
              {pending === "create"
                ? t("schedule.creating")
                : t("schedule.create")}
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
        <p className="context-muted">{t("schedule.loading")}</p>
      ) : items.length === 0 ? (
        <p className="context-muted">{t("schedule.emptyGroup")}</p>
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
                    ? t("schedule.nextRun", {
                        time: new Date(item.next_run_at).toLocaleString(
                          locale === "zh" ? "zh-CN" : "en-US",
                        ),
                      })
                    : t("schedule.paused")}
                  {item.scope === "agent" ? t("schedule.agentPrivate") : ""}
                  {item.created_by !== "owner" ? t("schedule.byAgent") : ""}
                </small>
                <p>{item.prompt}</p>
              </div>
              <button
                className="text-button"
                disabled={pending === item.id}
                onClick={() => void toggle(item)}
              >
                <Play size={12} />{" "}
                {item.enabled ? t("schedule.pause") : t("schedule.resume")}
              </button>
              <button
                className="icon-button"
                aria-label={t("schedule.deleteAria", { name: item.name })}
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
