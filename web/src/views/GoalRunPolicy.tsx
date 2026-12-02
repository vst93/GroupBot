import { useEffect, useState } from "react";
import { Pause, ShieldCheck } from "lucide-react";
import { api } from "../lib/api";
import type { GoalBudget, GoalLoopControl } from "../lib/types";

export function GoalRunPolicy({
  goalId,
  onError,
}: {
  goalId: string;
  onError: (message: string) => void;
}) {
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
          cause instanceof Error ? cause.message : "无法载入目标运行策略";
        setError(message);
        onError(message);
      })
      .finally(() => {
        if (current) setLoading(false);
      });
    return () => {
      current = false;
    };
  }, [goalId, onError]);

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
          throw new Error("每日运行次数须为 1–10000，留空表示不限。 ");
        if (cost !== null && (!Number.isFinite(cost) || cost <= 0))
          throw new Error("成本上限须为正数，留空表示不设置成本上限。");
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
          throw new Error("连续失败暂停阈值须为 1–100。");
        if (
          !Number.isInteger(policy.base_backoff_seconds) ||
          policy.base_backoff_seconds < 1 ||
          policy.base_backoff_seconds > 86400 ||
          !Number.isInteger(policy.max_backoff_seconds) ||
          policy.max_backoff_seconds < policy.base_backoff_seconds ||
          policy.max_backoff_seconds > 604800
        )
          throw new Error(
            "退避范围无效；基础须为 1 秒以上，最大值不得小于基础值且不得超过 7 天。",
          );
        if (
          !Number.isInteger(policy.no_progress_seconds) ||
          policy.no_progress_seconds < 0 ||
          policy.no_progress_seconds > 2592000
        )
          throw new Error("无进展暂停须为 0（关闭）或不超过 30 天的秒数。");
        const next = await api.setGoalLoop(loop, policy);
        setLoop(next);
      }
    } catch (cause) {
      const message =
        cause instanceof Error ? cause.message : "保存目标运行策略失败";
      setError(message);
      onError(message);
    } finally {
      setSaving(false);
    }
  };

  if (loading)
    return (
      <section className="settings-card" aria-busy="true">
        <p className="goal-muted">正在读取运行限制…</p>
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
          <h2 id="goal-run-policy-title">目标运行边界</h2>
          <p>
            {budget.revision === 0 && loop.revision === 0
              ? "默认不限运行次数且不启动监督；保存策略后才对该 Goal 生效。"
              : "仅约束此 Goal；达到预算或失败阈值后停止新调度，不自动重放不确定工作。"}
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
        <h3>每日预算（UTC）</h3>
        <label>
          调度运行上限
          <input
            type="number"
            min="1"
            max="10000"
            step="1"
            inputMode="numeric"
            value={dailyRuns}
            onChange={(event) => setDailyRuns(event.target.value)}
            placeholder="不限"
          />
        </label>
        <label>
          每日成本上限（USD）
          <input
            type="number"
            min="0.01"
            step="0.01"
            inputMode="decimal"
            value={dailyCost}
            onChange={(event) => setDailyCost(event.target.value)}
            placeholder="不设置"
          />
        </label>
        <p className="goal-muted">
          成本未知时会停止该目标后续调度，不会按零费用继续。成本控制是保守事后对账，不是供应商实时限额。今日运行{" "}
          {budget.runs_used_today} 次，租约预留 {budget.runs_reserved}{" "}
          次；已知费用{" "}
          {budget.cost_used_today_usd == null
            ? "未知"
            : `$${budget.cost_used_today_usd.toFixed(4)}`}{" "}
          {budget.cost_usage_unknown && "· 存在未知用量"}
        </p>
        <button
          className="secondary-button"
          disabled={
            saving ||
            (budget.revision === 0 && !dailyRuns.trim() && !dailyCost.trim())
          }
        >
          保存预算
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
          <Pause size={14} /> 失败与停滞保护
        </h3>
        {loop.pause_reason && (
          <p className="goal-muted" role="status">
            当前暂停原因：{loop.pause_reason}。需由 Owner 显式恢复目标。
          </p>
        )}
        <label>
          连续失败后暂停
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
            基础退避（秒）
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
            最大退避（秒）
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
          无进展自动暂停（秒；0 关闭）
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
        <p className="goal-muted">
          退避不会自动重试失败或未知副作用。watchdog
          依据持久任务状态判断停滞，不判断语义质量，也不会创建任务或在空闲时调用模型。
        </p>
        <button className="secondary-button" disabled={saving}>
          保存监督策略
        </button>
      </form>
    </section>
  );
}
