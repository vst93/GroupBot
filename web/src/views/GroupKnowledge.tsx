import { useCallback, useEffect, useState } from "react";
import { BookOpen, Check, Plus, RefreshCw, ScrollText, X } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import type {
  Group,
  GroupBlackboardEntry,
  GroupCharter,
  GroupCheckpoint,
} from "../lib/types";

// Checkpoint, blackboard and charter already existed on the server but had no
// entry point at all, so the group's shared cognition was unreachable. They are
// one surface here because they answer one question: what does this group
// collectively know and agree on right now?
// The service reports a closed set of checkpoint states. An unknown one is shown
// verbatim rather than hidden, so a new state is visible instead of blank.
function checkpointStatusLabel(status: string, t: (key: string) => string) {
  const keys: Record<string, string> = {
    current: "knowledge.statusCurrent",
    candidate: "knowledge.statusCandidate",
    rejected: "knowledge.statusRejected",
    archived: "knowledge.statusArchived",
  };
  const key = keys[status];
  return key ? t(key) : status;
}

export function GroupKnowledge({
  group,
  onError,
}: {
  group: Group;
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [checkpoint, setCheckpoint] = useState<GroupCheckpoint | null>(null);
  const [history, setHistory] = useState<GroupCheckpoint[]>([]);
  const [blackboard, setBlackboard] = useState<GroupBlackboardEntry[]>([]);
  const [charter, setCharter] = useState<GroupCharter | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [form, setForm] = useState({
    objective: "",
    constraints: "",
    questions: "",
  });
  const [entry, setEntry] = useState({ key: "", value: "" });
  const [rules, setRules] = useState("");

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const [current, past, board, groupCharter] = await Promise.all([
        api.checkpoint(group.id),
        api.checkpointHistory(group.id, 0, 20),
        api.blackboard(group.id),
        api.groupCharter(group.id),
      ]);
      const next =
        current && "id" in current ? (current as GroupCheckpoint) : null;
      setCheckpoint(next);
      setHistory(past.items);
      setBlackboard(board.items);
      setCharter(groupCharter);
      setRules(groupCharter?.decision_rules.join("\n") ?? "");
    } catch (error) {
      onError(
        error instanceof Error ? error.message : t("knowledge.loadFailed"),
      );
    } finally {
      setLoading(false);
    }
  }, [group.id, onError, t]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const run = async (action: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await action();
      await refresh();
    } catch (error) {
      onError(
        error instanceof Error ? error.message : t("knowledge.actionFailed"),
      );
    } finally {
      setBusy(false);
    }
  };

  if (loading) return <p className="field-hint">{t("knowledge.loading")}</p>;

  return (
    <div className="group-knowledge">
      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon blue">
            <BookOpen size={16} />
          </div>
          <div>
            <h2>{t("knowledge.checkpointTitle")}</h2>
            <p>{t("knowledge.checkpointSub")}</p>
          </div>
          <button
            className="icon-button"
            aria-label={t("knowledge.refresh")}
            onClick={() => void refresh()}
            disabled={busy}
          >
            <RefreshCw size={15} />
          </button>
        </div>
        {checkpoint ? (
          <div className="knowledge-checkpoint">
            <div className="knowledge-status">
              <span className={`memory-state ${checkpoint.status}`}>
                {checkpoint.status === "current"
                  ? t("knowledge.statusCurrent")
                  : checkpoint.status === "candidate"
                    ? t("knowledge.statusCandidate")
                    : checkpoint.status}
              </span>
              <span>r{checkpoint.revision}</span>
            </div>
            <p>{checkpoint.objective}</p>
            {checkpoint.constraints.length > 0 && (
              <ul>
                {checkpoint.constraints.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            )}
            {checkpoint.open_questions.length > 0 && (
              <div className="knowledge-questions">
                <b>{t("knowledge.openQuestions")}</b>
                <ul>
                  {checkpoint.open_questions.map((item) => (
                    <li key={item}>{item}</li>
                  ))}
                </ul>
              </div>
            )}
            {checkpoint.status === "candidate" && (
              <div className="entity-action-row">
                <button
                  className="secondary-button"
                  disabled={busy}
                  onClick={() =>
                    void run(() => api.reviewCheckpoint(checkpoint, "approve"))
                  }
                >
                  <Check size={14} /> {t("knowledge.approve")}
                </button>
                <button
                  className="text-button danger-text"
                  disabled={busy}
                  onClick={() =>
                    void run(() => api.reviewCheckpoint(checkpoint, "reject"))
                  }
                >
                  <X size={14} /> {t("knowledge.reject")}
                </button>
              </div>
            )}
          </div>
        ) : (
          <p className="field-hint">{t("knowledge.noCheckpoint")}</p>
        )}
        <form
          className="knowledge-form"
          onSubmit={(event) => {
            event.preventDefault();
            void run(async () => {
              await api.createCheckpoint(group.id, {
                objective: form.objective.trim(),
                constraints: form.constraints
                  .split("\n")
                  .map((line) => line.trim())
                  .filter(Boolean),
                artifact_refs: [],
                open_questions: form.questions
                  .split("\n")
                  .map((line) => line.trim())
                  .filter(Boolean),
              });
              setForm({ objective: "", constraints: "", questions: "" });
            });
          }}
        >
          <label htmlFor="checkpoint-objective">
            {t("knowledge.objectiveLabel")}
          </label>
          <textarea
            id="checkpoint-objective"
            rows={2}
            required
            value={form.objective}
            onChange={(event) =>
              setForm((current) => ({
                ...current,
                objective: event.target.value,
              }))
            }
            placeholder={t("knowledge.objectivePlaceholder")}
          />
          <label htmlFor="checkpoint-constraints">
            {t("knowledge.constraintsLabel")}
          </label>
          <textarea
            id="checkpoint-constraints"
            rows={2}
            value={form.constraints}
            onChange={(event) =>
              setForm((current) => ({
                ...current,
                constraints: event.target.value,
              }))
            }
          />
          <label htmlFor="checkpoint-questions">
            {t("knowledge.questionsLabel")}
          </label>
          <textarea
            id="checkpoint-questions"
            rows={2}
            value={form.questions}
            onChange={(event) =>
              setForm((current) => ({
                ...current,
                questions: event.target.value,
              }))
            }
          />
          <button
            className="secondary-button"
            type="submit"
            disabled={busy || !form.objective.trim()}
          >
            <Plus size={14} /> {t("knowledge.submitCheckpoint")}
          </button>
        </form>
        {history.length > 1 && (
          <details className="knowledge-history">
            <summary>
              {t("knowledge.history", { count: history.length })}
            </summary>
            <ul>
              {history.slice(1).map((item) => (
                <li key={item.id}>
                  <span className={`memory-state ${item.status}`}>
                    {checkpointStatusLabel(item.status, t)}
                  </span>
                  <span>r{item.revision}</span>
                  <span>{item.objective}</span>
                </li>
              ))}
            </ul>
          </details>
        )}
      </section>

      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon violet">
            <ScrollText size={16} />
          </div>
          <div>
            <h2>{t("knowledge.boardTitle")}</h2>
            <p>{t("knowledge.boardSub")}</p>
          </div>
        </div>
        {blackboard.length === 0 ? (
          <p className="field-hint">{t("knowledge.boardEmpty")}</p>
        ) : (
          <ul className="knowledge-board">
            {blackboard.map((item) => (
              <li key={item.id}>
                <div>
                  <b>{item.key}</b>
                  <p>{item.value}</p>
                </div>
                <span>r{item.revision}</span>
              </li>
            ))}
          </ul>
        )}
        <form
          className="knowledge-form"
          onSubmit={(event) => {
            event.preventDefault();
            const existing = blackboard.find(
              (item) => item.key === entry.key.trim(),
            );
            void run(async () => {
              await api.setBlackboard(group.id, {
                key: entry.key.trim(),
                value: entry.value.trim(),
                revision: existing?.revision ?? 0,
              });
              setEntry({ key: "", value: "" });
            });
          }}
        >
          <label htmlFor="board-key">{t("knowledge.keyLabel")}</label>
          <input
            id="board-key"
            required
            maxLength={80}
            value={entry.key}
            onChange={(event) =>
              setEntry((current) => ({ ...current, key: event.target.value }))
            }
          />
          <label htmlFor="board-value">{t("knowledge.valueLabel")}</label>
          <textarea
            id="board-value"
            rows={2}
            required
            value={entry.value}
            onChange={(event) =>
              setEntry((current) => ({ ...current, value: event.target.value }))
            }
          />
          <button
            className="secondary-button"
            type="submit"
            disabled={busy || !entry.key.trim() || !entry.value.trim()}
          >
            <Plus size={14} /> {t("knowledge.writeBoard")}
          </button>
        </form>
      </section>

      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon blue">
            <ScrollText size={16} />
          </div>
          <div>
            <h2>{t("knowledge.charterTitle")}</h2>
            <p>{t("knowledge.charterSub")}</p>
          </div>
        </div>
        {charter && (
          <p className="field-hint">
            {t("knowledge.charterMeta", {
              revision: charter.revision,
              count: charter.boundaries.length,
            })}
          </p>
        )}
        <form
          className="knowledge-form"
          onSubmit={(event) => {
            event.preventDefault();
            if (!charter) return;
            void run(() =>
              api.setGroupCharter(group.id, {
                expected_revision: charter.revision,
                decision_rules: rules
                  .split("\n")
                  .map((line) => line.trim())
                  .filter(Boolean),
              }),
            );
          }}
        >
          <label htmlFor="charter-rules">{t("knowledge.rulesLabel")}</label>
          <textarea
            id="charter-rules"
            rows={4}
            value={rules}
            onChange={(event) => setRules(event.target.value)}
          />
          <button
            className="secondary-button"
            type="submit"
            disabled={busy || !charter}
          >
            {t("knowledge.saveRules")}
          </button>
        </form>
      </section>
    </div>
  );
}
