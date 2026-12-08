import { useCallback, useEffect, useState } from "react";
import { Bot, CalendarClock, Users } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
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
  const { t, locale } = usePreferences();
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
      const message = nativeRequestError(e, t);
      setError(message);
      onError(message);
    } finally {
      setLoading(false);
    }
  }, [onError, t]);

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
      const message = nativeRequestError(e, t);
      setError(message);
      onError(message);
    } finally {
      setPending("");
    }
  };

  const targetName = (item: ScheduledTask) =>
    item.scope === "agent"
      ? (agents.find((a) => a.id === item.agent_id)?.name ??
        t("schedule.archivedAgent"))
      : (groups.find((g) => g.id === item.group_id)?.name ??
        t("schedule.archivedGroup"));

  const intervalLabel = (minutes: number) =>
    minutes % 1440 === 0
      ? t("schedule.everyDays", { count: minutes / 1440 })
      : minutes % 60 === 0
        ? t("schedule.everyHours", { count: minutes / 60 })
        : t("schedule.everyMinutes", { count: minutes });

  const groupCount = items.filter((i) => i.scope === "group").length;
  const agentCount = items.filter((i) => i.scope === "agent").length;

  return (
    <>
      <div className="section-intro">
        <div>
          <h2>{t("schedule.title")}</h2>
          <p>{t("schedule.intro")}</p>
        </div>
        <button className="secondary-button" onClick={() => void load()}>
          {t("schedule.refresh")}
        </button>
      </div>
      {items.length > 0 && (
        <div className="schedule-summary">
          <span>
            <Users size={14} />{" "}
            {t("schedule.groupCount", { count: groupCount })}
          </span>
          <span>
            <Bot size={14} /> {t("schedule.agentCount", { count: agentCount })}
          </span>
          <span>
            <CalendarClock size={14} />{" "}
            {t("schedule.enabledCount", {
              count: items.filter((i) => i.enabled).length,
            })}
          </span>
        </div>
      )}
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {loading && items.length === 0 ? (
        <p className="context-muted">{t("schedule.loading")}</p>
      ) : items.length === 0 ? (
        <div className="management-empty">
          <CalendarClock size={24} />
          <b>{t("schedule.empty")}</b>
          <span>{t("schedule.emptyHint")}</span>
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
                    ? t("schedule.nextRun", {
                        time: new Date(item.next_run_at).toLocaleString(
                          locale === "zh" ? "zh-CN" : "en-US",
                        ),
                      })
                    : t("schedule.paused")}
                  {item.created_by !== "owner" ? t("schedule.byAgent") : ""}
                </small>
                <p>{item.prompt}</p>
              </div>
              <button
                className="text-button"
                disabled={pending === item.id}
                onClick={() => void toggle(item)}
              >
                {item.enabled ? t("schedule.pause") : t("schedule.resume")}
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
