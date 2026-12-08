import { useCallback, useEffect, useState } from "react";
import { Activity, RefreshCw } from "lucide-react";
import { api } from "../lib/api";
import type { UsageReport } from "../lib/types";

// Usage is shown as "unknown" rather than 0 when the provider did not report
// it. Goal budgets are built on this distinction, so the UI must not hide it.
function money(value?: number | null) {
  if (value === null || value === undefined) return "未知";
  return `$${value.toFixed(4)}`;
}

function tokens(value?: number | null) {
  if (value === null || value === undefined) return "未知";
  return value.toLocaleString();
}

const ranges = [
  { days: 7, label: "7 天" },
  { days: 30, label: "30 天" },
  { days: 90, label: "90 天" },
];

export function UsageOverview({
  onError,
}: {
  onError: (message: string) => void;
}) {
  const [days, setDays] = useState(30);
  const [report, setReport] = useState<UsageReport | null>(null);
  const [loading, setLoading] = useState(true);
  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      setReport(await api.usage(days));
    } catch (error) {
      onError(error instanceof Error ? error.message : "无法载入用量");
    } finally {
      setLoading(false);
    }
  }, [days, onError]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  return (
    <div className="section-overlay">
      <div className="section-intro">
        <div>
          <p className="eyebrow">USAGE</p>
          <h2>用量与费用</h2>
          <p>
            只统计你自己的 Run。供应商未报告的用量标记为「未知」，不会按零计入。
          </p>
        </div>
        <div className="usage-actions">
          <div className="memory-tabs" role="tablist" aria-label="时间范围">
            {ranges.map((range) => (
              <button
                key={range.days}
                role="tab"
                aria-selected={days === range.days}
                className={days === range.days ? "active" : ""}
                onClick={() => setDays(range.days)}
              >
                {range.label}
              </button>
            ))}
          </div>
          <button
            className="icon-button"
            aria-label="刷新用量"
            onClick={() => void refresh()}
            disabled={loading}
          >
            <RefreshCw size={15} />
          </button>
        </div>
      </div>
      {loading && !report ? (
        <div className="empty-state">正在汇总用量…</div>
      ) : !report ? (
        <div className="empty-state">暂无用量数据。</div>
      ) : (
        <>
          <div className="usage-cards">
            <UsageCard
              label="运行次数"
              value={report.total.runs.toLocaleString()}
            />
            <UsageCard
              label="输入 tokens"
              value={tokens(report.total.input_tokens)}
            />
            <UsageCard
              label="输出 tokens"
              value={tokens(report.total.output_tokens)}
            />
            <UsageCard label="已知费用" value={money(report.total.cost_usd)} />
            <UsageCard
              label="未知费用运行"
              value={report.unknown_runs.toLocaleString()}
              warning={report.unknown_runs > 0}
            />
          </div>
          <div className="usage-grid">
            <UsageTable title="按 Agent" items={report.by_agent} />
            <UsageTable title="按模型" items={report.by_model} />
          </div>
          <section className="settings-card">
            <div className="settings-card-head">
              <div className="context-icon blue">
                <Activity size={16} />
              </div>
              <div>
                <h2>按天</h2>
                <p>自 {report.since.slice(0, 10)} 起</p>
              </div>
            </div>
            <UsageTable title="" items={report.by_day} />
          </section>
          <p className="field-hint">
            原生 Pi Run 的 token 与费用常由 Profile 侧决定，GroupBot
            只能记录供应商回报的值。缺失即「未知」，不能当作零成本用于预算判断。
          </p>
        </>
      )}
    </div>
  );
}

function UsageCard({
  label,
  value,
  warning,
}: {
  label: string;
  value: string;
  warning?: boolean;
}) {
  return (
    <div className={`usage-card ${warning ? "usage-card-warning" : ""}`}>
      <span>{label}</span>
      <b>{value}</b>
    </div>
  );
}

function UsageTable({
  title,
  items,
}: {
  title: string;
  items: UsageReport["by_agent"];
}) {
  if (items.length === 0)
    return <p className="field-hint">这一范围内没有记录。</p>;
  return (
    <div className="usage-table-wrap">
      {title && <h3>{title}</h3>}
      <table className="usage-table">
        <thead>
          <tr>
            <th>对象</th>
            <th>运行</th>
            <th>输入</th>
            <th>输出</th>
            <th>费用</th>
            <th>未知</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => (
            <tr key={item.key}>
              <td>{item.label}</td>
              <td>{item.runs.toLocaleString()}</td>
              <td>{tokens(item.input_tokens)}</td>
              <td>{tokens(item.output_tokens)}</td>
              <td>{money(item.cost_usd)}</td>
              <td className={item.unknown_runs > 0 ? "usage-unknown" : ""}>
                {item.unknown_runs.toLocaleString()}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
