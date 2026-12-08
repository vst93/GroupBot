import { useCallback, useEffect, useState } from "react";
import { ArrowRight, Ban, CircleAlert, Inbox, RotateCcw } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import type { HumanInboxItem } from "../lib/types";

// Kinds are a closed set, so each one maps to a dictionary key instead of a
// literal that would stay Chinese in an English UI.
const kindKeys: Record<HumanInboxItem["kind"], string> = {
  approval: "inbox.kindApproval",
  artifact: "inbox.kindResult",
  task: "inbox.kindTask",
  goal: "inbox.kindGoal",
  job: "inbox.kindSchedule",
  memory: "inbox.kindMemory",
};

export function HumanInbox({
  onError,
  onOpenItem,
}: {
  onError: (message: string) => void;
  onOpenItem: (item: HumanInboxItem) => void;
}) {
  const { t } = usePreferences();
  const [items, setItems] = useState<HumanInboxItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [acting, setActing] = useState<string | null>(null);
  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      setItems(await api.humanInbox());
    } catch (error) {
      onError(error instanceof Error ? error.message : t("inbox.loadFailed"));
    } finally {
      setLoading(false);
    }
  }, [onError, t]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  const resolveTask = async (
    item: HumanInboxItem,
    action: "reset" | "cancel",
  ) => {
    if (action === "cancel" && !window.confirm(t("inbox.cancelTaskConfirm")))
      return;
    setActing(`${item.kind}:${item.id}`);
    try {
      await api.resolveTask(item.id, action);
      await refresh();
    } catch (error) {
      onError(
        error instanceof Error ? error.message : t("inbox.taskResumeFailed"),
      );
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
      onError(
        error instanceof Error
          ? error.message
          : t("inbox.scheduleReconcileFailed"),
      );
    } finally {
      setActing(null);
    }
  };

  return (
    <div className="section-overlay">
      <div className="section-intro">
        <div>
          <p className="eyebrow">{t("eyebrow.inbox")}</p>
          <h2>{t("inbox.title")}</h2>
          <p>{t("inbox.subtitle")}</p>
        </div>
        <button className="secondary-button" onClick={() => void refresh()}>
          {t("inbox.refresh")}
        </button>
      </div>
      {loading ? (
        <div className="empty-state">{t("inbox.loading")}</div>
      ) : items.length === 0 ? (
        <div className="empty-state">
          <Inbox size={22} />
          <h3>{t("inbox.empty")}</h3>
          <p>{t("inbox.emptyHint")}</p>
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
                <span className="inbox-kind">{t(kindKeys[item.kind])}</span>
                <h3>{item.title}</h3>
                <p>
                  {item.group_name || t("inbox.memoryScope")} ·{" "}
                  {item.kind === "memory" ? t("inbox.pending") : item.status}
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
                      <RotateCcw size={14} /> {t("common.reset")}
                    </button>
                    <button
                      className="text-button danger-text"
                      disabled={acting === `${item.kind}:${item.id}`}
                      onClick={() => void resolveTask(item, "cancel")}
                    >
                      <Ban size={14} /> {t("common.cancel")}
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
                      <RotateCcw size={14} /> {t("inbox.reconcileResume")}
                    </button>
                  )}
                <button
                  className="secondary-button"
                  onClick={() => onOpenItem(item)}
                >
                  {item.kind === "task"
                    ? t("inbox.viewTask")
                    : item.kind === "goal"
                      ? t("inbox.viewGoal")
                      : item.kind === "job"
                        ? t("inbox.reconcile")
                        : item.kind === "memory"
                          ? t("inbox.reviewMemory")
                          : t("inbox.openReview")}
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
