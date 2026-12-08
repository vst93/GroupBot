import { useEffect, useState } from "react";
import { Pause, ShieldCheck } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import type { GoalBudget, GoalLoopControl } from "../lib/types";

export function GoalRunPolicy({
  goalId,
  onError,
}: {
  goalId: string;
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [budget, setBudget] = useState<GoalBudget | null>(null);
  const [loop, setLoop] = useState<GoalLoopControl | null>(null);
  const [dailyRuns, setDailyRuns] = useState("");
  const [dailyCost, setDailyCost] = useState("");
  const [failureLimit, setFailureLimit] = useState("3");
  const [baseBackoff, setBaseBackoff] = useState("30");
  const [maxBackoff, setMaxBackoff] = useState("600");
  const [noProgress, setNoProgress] = useState("0");
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let current = true;
    setLoading(true);
    setError("");
    Promise.all([api.goalBudget(goalId), api.goalLoop(goalId)])
      .then(([nextBudget, nextLoop]) => {
        if (!current) return;
        setBudget(nextBudget);
        setLoop(nextLoop);
        setDailyRuns(nextBudget.daily_run_limit?.toString() ?? "");
        setDailyCost(nextBudget.daily_cost_limit_usd?.toString() ?? "");
        setFailureLimit((nextLoop.failure_limit || 3).toString());
        setBaseBackoff((nextLoop.base_backoff_seconds || 30).toString());
        setMaxBackoff((nextLoop.max_backoff_seconds || 600).toString());
        setNoProgress(nextLoop.no_progress_seconds.toString());
      })
      .catch((cause) => {
        if (!current) return;
        const message =
          cause instanceof Error ? cause.message : t("policy2.loadFailed");
        setError(message);
        onError(message);
      })
      .finally(() => {
        if (current) setLoading(false);
      });
    return () => {
      current = false;
    };
  }, [goalId, onError, t]);

  const save = async (kind: "budget" | "loop") => {
    if (!budget || !loop) return;
    setSaving(true);
    setError("");
    try {
      if (kind === "budget") {
        const runs = dailyRuns.trim() ? Number(dailyRuns) : null;
        const cost = dailyCost.trim() ? Number(dailyCost) : null;
        if (
          runs !== null &&
          (!Number.isInteger(runs) || runs < 1 || runs > 10000)
        )
          throw new Error(t("policy2.runsInvalid"));
        if (cost !== null && (!Number.isFinite(cost) || cost <= 0))
          throw new Error(t("policy2.costInvalid"));
        const next = await api.setGoalBudget(budget, runs, cost);
        setBudget(next);
      } else {
        const policy = {
          failure_limit: Number(failureLimit),
          base_backoff_seconds: Number(baseBackoff),
          max_backoff_seconds: Number(maxBackoff),
          no_progress_seconds: Number(noProgress),
        };
        if (
          !Number.isInteger(policy.failure_limit) ||
          policy.failure_limit < 1 ||
          policy.failure_limit > 100
        )
          throw new Error(t("policy2.failureInvalid"));
        if (
          !Number.isInteger(policy.base_backoff_seconds) ||
          policy.base_backoff_seconds < 1 ||
          policy.base_backoff_seconds > 86400 ||
          !Number.isInteger(policy.max_backoff_seconds) ||
          policy.max_backoff_seconds < policy.base_backoff_seconds ||
          policy.max_backoff_seconds > 604800
        )
          throw new Error(t("policy2.backoffInvalid"));
        if (
          !Number.isInteger(policy.no_progress_seconds) ||
          policy.no_progress_seconds < 0 ||
          policy.no_progress_seconds > 2592000
        )
          throw new Error(t("policy2.noProgressInvalid"));
        const next = await api.setGoalLoop(loop, policy);
        setLoop(next);
      }
    } catch (cause) {
      const message =
        cause instanceof Error ? cause.message : t("policy2.saveFailed");
      setError(message);
      onError(message);
    } finally {
      setSaving(false);
    }
  };

  if (loading)
    return (
      <section className="settings-card" aria-busy="true">
        <p className="goal-muted">{t("policy2.loading")}</p>
      </section>
    );
  if (!budget || !loop) return null;

  return (
    <section
      className="settings-card goal-run-policy"
      aria-labelledby="goal-run-policy-title"
    >
      <div className="settings-card-head">
        <div className="context-icon blue">
          <ShieldCheck size={16} />
        </div>
        <div>
          <h2 id="goal-run-policy-title">{t("policy2.title")}</h2>
          <p>
            {budget.revision === 0 && loop.revision === 0
              ? t("policy2.defaultNote")
              : t("policy2.scopeNote")}
          </p>
        </div>
      </div>
      {error && (
        <p className="goal-policy-error" role="alert">
          {error}
        </p>
      )}
      <form
        className="goal-create-form"
        onSubmit={(event) => {
          event.preventDefault();
          void save("budget");
        }}
      >
        <h3>{t("policy2.dailyBudget")}</h3>
        <label>
          {t("policy2.runLimit")}
          <input
            type="number"
            min="1"
            max="10000"
            step="1"
            inputMode="numeric"
            value={dailyRuns}
            onChange={(event) => setDailyRuns(event.target.value)}
            placeholder={t("policy2.unlimited")}
          />
        </label>
        <label>
          {t("policy2.dailyCost")}
          <input
            type="number"
            min="0.01"
            step="0.01"
            inputMode="decimal"
            value={dailyCost}
            onChange={(event) => setDailyCost(event.target.value)}
            placeholder={t("policy2.notSet")}
          />
        </label>
        <p className="goal-muted">
          {t("policy2.usageNote", {
            runs: budget.runs_used_today,
            reserved: budget.runs_reserved,
            cost:
              budget.cost_used_today_usd == null
                ? t("policy2.costUnknown")
                : `$${budget.cost_used_today_usd.toFixed(4)}`,
            unknown: budget.cost_usage_unknown ? t("policy2.unknownUsage") : "",
          })}
        </p>
        <button
          className="secondary-button"
          disabled={
            saving ||
            (budget.revision === 0 && !dailyRuns.trim() && !dailyCost.trim())
          }
        >
          {t("policy2.saveBudget")}
        </button>
      </form>
      <form
        className="goal-create-form"
        onSubmit={(event) => {
          event.preventDefault();
          void save("loop");
        }}
      >
        <h3>
          <Pause size={14} /> {t("policy2.protection")}
        </h3>
        {loop.pause_reason && (
          <p className="goal-muted" role="status">
            {t("policy2.pauseReason", { reason: loop.pause_reason })}
          </p>
        )}
        <label>
          {t("policy2.failureLimit")}
          <input
            type="number"
            min="1"
            max="100"
            step="1"
            inputMode="numeric"
            value={failureLimit}
            onChange={(event) => setFailureLimit(event.target.value)}
          />
        </label>
        <div className="goal-policy-grid">
          <label>
            {t("policy2.baseBackoff")}
            <input
              type="number"
              min="1"
              max="86400"
              step="1"
              inputMode="numeric"
              value={baseBackoff}
              onChange={(event) => setBaseBackoff(event.target.value)}
            />
          </label>
          <label>
            {t("policy2.maxBackoff")}
            <input
              type="number"
              min="1"
              max="604800"
              step="1"
              inputMode="numeric"
              value={maxBackoff}
              onChange={(event) => setMaxBackoff(event.target.value)}
            />
          </label>
        </div>
        <label>
          {t("policy2.noProgress")}
          <input
            type="number"
            min="0"
            max="2592000"
            step="1"
            inputMode="numeric"
            value={noProgress}
            onChange={(event) => setNoProgress(event.target.value)}
          />
        </label>
        <p className="goal-muted">{t("policy2.watchdogNote")}</p>
        <button className="secondary-button" disabled={saving}>
          {t("policy2.saveLoop")}
        </button>
      </form>
    </section>
  );
}
