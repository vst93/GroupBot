import { RefreshCw } from "lucide-react";
import { usePreferences } from "../lib/prefs";
import type { NativeHistoryItem } from "../lib/types";

// Event types are a closed set, so each one maps to a dictionary key. An
// unrecognised type is shown verbatim rather than as an invented label.
const typeKeys: Record<string, string> = {
  "run.queued": "history.type.run.queued",
  "run.started": "history.type.run.started",
  "run.delta": "history.type.run.delta",
  "run.completed": "history.type.run.completed",
  "run.failed": "history.type.run.failed",
  "run.cancelled": "history.type.run.cancelled",
  "run.interrupted": "history.type.run.interrupted",
  "native.session": "history.type.native.session",
  "native.profile_changed": "history.type.native.profile_changed",
};

export function NativeHistoryPanel({
  items,
  loading,
  error,
  hasMore,
  onRefresh,
  onMore,
}: {
  items: NativeHistoryItem[];
  loading: boolean;
  error: string;
  hasMore: boolean;
  onRefresh: () => void;
  onMore: () => void;
}) {
  const { t, locale } = usePreferences();
  return (
    <section className="native-history-panel" aria-label={t("history.aria")}>
      <div className="native-history-heading">
        <div>
          <strong>{t("history.title")}</strong>
          <span>{t("history.sub")}</span>
        </div>
        <button
          className="icon-button"
          aria-label={t("history.refresh")}
          onClick={onRefresh}
          disabled={loading}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      <p className="native-history-boundary">{t("history.boundary")}</p>
      {error ? (
        <p className="native-error" role="alert">
          {error}
        </p>
      ) : loading && items.length === 0 ? (
        <p role="status">{t("history.loading")}</p>
      ) : items.length === 0 ? (
        <p>{t("history.empty")}</p>
      ) : (
        <ol className="native-history-list">
          {items.map((item) => (
            <li key={item.cursor}>
              <span>
                {typeKeys[item.type] ? t(typeKeys[item.type]) : item.type}
              </span>
              <span>
                {item.status ?? item.error_code ?? t("history.recorded")}
              </span>
              <time dateTime={item.occurred_at}>
                {new Date(item.occurred_at).toLocaleTimeString(
                  locale === "zh" ? "zh-CN" : "en-US",
                  {
                    hour: "2-digit",
                    minute: "2-digit",
                  },
                )}
              </time>
            </li>
          ))}
        </ol>
      )}
      {hasMore && (
        <button
          className="text-button native-history-more"
          onClick={onMore}
          disabled={loading}
        >
          {loading ? t("history.loadingMore") : t("history.loadMore")}
        </button>
      )}
    </section>
  );
}
