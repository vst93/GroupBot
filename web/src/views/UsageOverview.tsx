import { useCallback, useEffect, useState } from "react";
import { Activity, RefreshCw } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import type { UsageReport } from "../lib/types";

// Usage is shown as "unknown" rather than 0 when the provider did not report
// it. Goal budgets are built on this distinction, so the UI must not hide it.
function money(value: number | null | undefined, t: (key: string) => string) {
  if (value === null || value === undefined) return t("usage.unknown");
  return `$${value.toFixed(4)}`;
}

function tokens(value: number | null | undefined, t: (key: string) => string) {
  if (value === null || value === undefined) return t("usage.unknown");
  return value.toLocaleString();
}

const rangeDays = [7, 30, 90];

export function UsageOverview({
  onError,
}: {
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [days, setDays] = useState(30);
  const [report, setReport] = useState<UsageReport | null>(null);
  const [loading, setLoading] = useState(true);
  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      setReport(await api.usage(days));
    } catch (error) {
      onError(error instanceof Error ? error.message : t("usage.loadFailed"));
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
          <p className="eyebrow">{t("eyebrow.usage")}</p>
          <h2>{t("usage.title")}</h2>
          <p>{t("usage.intro")}</p>
        </div>
        <div className="usage-actions">
          <div
            className="memory-tabs"
            role="tablist"
            aria-label={t("usage.range")}
          >
            {rangeDays.map((value) => (
              <button
                key={value}
                role="tab"
                aria-selected={days === value}
                className={days === value ? "active" : ""}
                onClick={() => setDays(value)}
              >
                {t("usage.days", { days: value })}
              </button>
            ))}
          </div>
          <button
            className="icon-button"
            aria-label={t("usage.refresh")}
            onClick={() => void refresh()}
            disabled={loading}
          >
            <RefreshCw size={15} />
          </button>
        </div>
      </div>
      {loading && !report ? (
        <div className="empty-state">{t("usage.loading")}</div>
      ) : !report ? (
        <div className="empty-state">{t("usage.empty")}</div>
      ) : (
        <>
          <div className="usage-cards">
            <UsageCard
              label={t("usage.runs")}
              value={report.total.runs.toLocaleString()}
            />
            <UsageCard
              label={t("usage.inputTokens")}
              value={tokens(report.total.input_tokens, t)}
            />
            <UsageCard
              label={t("usage.outputTokens")}
              value={tokens(report.total.output_tokens, t)}
            />
            <UsageCard
              label={t("usage.knownCost")}
              value={money(report.total.cost_usd, t)}
            />
            <UsageCard
              label={t("usage.unknownRuns")}
              value={report.unknown_runs.toLocaleString()}
              warning={report.unknown_runs > 0}
            />
          </div>
          <div className="usage-grid">
            <UsageTable title={t("usage.byAgent")} items={report.by_agent} />
            <UsageTable title={t("usage.byModel")} items={report.by_model} />
          </div>
          <section className="settings-card">
            <div className="settings-card-head">
              <div className="context-icon blue">
                <Activity size={16} />
              </div>
              <div>
                <h2>{t("usage.byDay")}</h2>
                <p>{t("usage.since", { date: report.since.slice(0, 10) })}</p>
              </div>
            </div>
            <UsageTable title="" items={report.by_day} />
          </section>
          <p className="field-hint">{t("usage.nativeNote")}</p>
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

// The service sends only the facts it knows. A bucket with no label is a case the
// client names itself, because the server cannot know the reader's language.
function bucketLabel(
  bucket: UsageReport["by_agent"][number],
  t: (key: string) => string,
) {
  if (bucket.key === "total") return t("usage.total");
  if (bucket.label) return bucket.label;
  if (bucket.key === "unknown") return t("usage.unknownModel");
  return t("usage.archivedAgent");
}

function UsageTable({
  title,
  items,
}: {
  title: string;
  items: UsageReport["by_agent"];
}) {
  const { t } = usePreferences();
  if (items.length === 0)
    return <p className="field-hint">{t("usage.noRecords")}</p>;
  return (
    <div className="usage-table-wrap">
      {title && <h3>{title}</h3>}
      <table className="usage-table">
        <thead>
          <tr>
            <th>{t("usage.colObject")}</th>
            <th>{t("usage.colRuns")}</th>
            <th>{t("usage.colInput")}</th>
            <th>{t("usage.colOutput")}</th>
            <th>{t("usage.colCost")}</th>
            <th>{t("usage.colUnknown")}</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => (
            <tr key={item.key}>
              <td>{bucketLabel(item, t)}</td>
              <td>{item.runs.toLocaleString()}</td>
              <td>{tokens(item.input_tokens, t)}</td>
              <td>{tokens(item.output_tokens, t)}</td>
              <td>{money(item.cost_usd, t)}</td>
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
