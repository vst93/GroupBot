import { useCallback, useEffect, useState } from "react";
import { Check, Gavel, Plus, RefreshCw, Sparkles, X } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import type {
  Group,
  GroupCapability,
  GroupProposal,
  ReflectionControl,
  ReflectionRequest,
} from "../lib/types";

// Proposals, strategy, reflection and capabilities all existed on the server
// with no UI, so "governance" was a design document rather than a feature. They
// live on one tab because each answers the same question: who decided this, and
// on what evidence?
// Reflection states are a closed enum; an unknown one is shown verbatim.
function reflectionStatusLabel(status: string, t: (key: string) => string) {
  const known = ["queued", "completed", "failed", "cancelled"];
  return known.includes(status) ? t(`gov.reflection.${status}`) : status;
}

export function GroupGovernance({
  group,
  onError,
}: {
  group: Group;
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [proposals, setProposals] = useState<GroupProposal[]>([]);
  const [reflections, setReflections] = useState<ReflectionRequest[]>([]);
  const [control, setControl] = useState<ReflectionControl | null>(null);
  const [capabilities, setCapabilities] = useState<GroupCapability[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [draft, setDraft] = useState({ title: "", body: "" });
  const [capability, setCapability] = useState({ tag: "", description: "" });

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const [proposalPage, reflectionPage, reflectionControl, capabilityPage] =
        await Promise.all([
          api.groupProposals(group.id),
          api.reflections(group.id),
          api.reflectionControl(group.id),
          api.listGroupCapabilities(group.id),
        ]);
      setProposals(proposalPage.items);
      setReflections(reflectionPage.items);
      setControl(reflectionControl);
      setCapabilities(capabilityPage.items);
    } catch (error) {
      onError(error instanceof Error ? error.message : t("gov.loadFailed"));
    } finally {
      setLoading(false);
    }
  }, [group.id, onError]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const run = async (action: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await action();
      await refresh();
    } catch (error) {
      onError(error instanceof Error ? error.message : t("gov.actionFailed"));
    } finally {
      setBusy(false);
    }
  };

  if (loading) return <p className="field-hint">{t("gov.loading")}</p>;

  return (
    <div className="group-knowledge">
      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon blue">
            <Gavel size={16} />
          </div>
          <div>
            <h2>{t("gov.proposalsTitle")}</h2>
            <p>{t("gov.proposalsSub")}</p>
          </div>
          <button
            className="icon-button"
            aria-label={t("gov.refresh")}
            onClick={() => void refresh()}
            disabled={busy}
          >
            <RefreshCw size={15} />
          </button>
        </div>
        {proposals.length === 0 ? (
          <p className="field-hint">{t("gov.noProposals")}</p>
        ) : (
          <ul className="knowledge-board">
            {proposals.map((proposal) => (
              <li key={proposal.id}>
                <div>
                  <b>{proposal.title}</b>
                  <p>{proposal.body}</p>
                  <span className={`memory-state ${proposal.status}`}>
                    {proposal.status === "open"
                      ? t("gov.status.open")
                      : proposal.status === "accepted"
                        ? t("gov.status.accepted")
                        : proposal.status === "rejected"
                          ? t("gov.status.rejected")
                          : proposal.status}
                  </span>
                  {proposal.decision && (
                    <p>{t("gov.decision", { decision: proposal.decision })}</p>
                  )}
                </div>
                {proposal.status === "open" && (
                  <div className="governance-actions">
                    <button
                      className="secondary-button"
                      disabled={busy}
                      onClick={() =>
                        void run(() =>
                          api.transitionGroupProposal(
                            proposal,
                            "accepted",
                            "Owner approved",
                          ),
                        )
                      }
                    >
                      <Check size={13} /> {t("gov.approve")}
                    </button>
                    <button
                      className="text-button danger-text"
                      disabled={busy}
                      onClick={() =>
                        void run(() =>
                          api.transitionGroupProposal(
                            proposal,
                            "rejected",
                            "Owner rejected",
                          ),
                        )
                      }
                    >
                      <X size={13} /> {t("gov.reject")}
                    </button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
        <form
          className="knowledge-form"
          onSubmit={(event) => {
            event.preventDefault();
            void run(async () => {
              await api.createGroupProposal(group.id, {
                title: draft.title.trim(),
                body: draft.body.trim(),
              });
              setDraft({ title: "", body: "" });
            });
          }}
        >
          <label htmlFor="proposal-title">{t("gov.titleLabel")}</label>
          <input
            id="proposal-title"
            required
            maxLength={200}
            value={draft.title}
            onChange={(event) =>
              setDraft((current) => ({ ...current, title: event.target.value }))
            }
          />
          <label htmlFor="proposal-body">{t("gov.bodyLabel")}</label>
          <textarea
            id="proposal-body"
            rows={3}
            required
            value={draft.body}
            onChange={(event) =>
              setDraft((current) => ({ ...current, body: event.target.value }))
            }
          />
          <button
            className="secondary-button"
            type="submit"
            disabled={busy || !draft.title.trim() || !draft.body.trim()}
          >
            <Plus size={14} /> {t("gov.submit")}
          </button>
        </form>
      </section>

      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon violet">
            <Sparkles size={16} />
          </div>
          <div>
            <h2>{t("gov.reflectionsTitle")}</h2>
            <p>{t("gov.reflectionsSub")}</p>
          </div>
        </div>
        {control && (
          <label className="native-confirm">
            <input
              type="checkbox"
              checked={control.enabled}
              disabled={busy}
              onChange={(event) =>
                void run(() =>
                  api.setReflectionControl(group.id, {
                    enabled: event.target.checked,
                    daily_run_limit: control.daily_run_limit,
                    revision: control.revision,
                  }),
                )
              }
            />
            <span>
              {t("gov.reflectionToggle", { limit: control.daily_run_limit })}
            </span>
          </label>
        )}
        {reflections.length === 0 ? (
          <p className="field-hint">{t("gov.noReflections")}</p>
        ) : (
          <ul className="knowledge-board">
            {reflections.map((reflection) => (
              <li key={reflection.id}>
                <div>
                  <b>{reflection.trigger}</b>
                  <p>{reflection.result || t("gov.noResult")}</p>
                  <span className={`memory-state ${reflection.status}`}>
                    {reflectionStatusLabel(reflection.status, t)}
                  </span>
                </div>
              </li>
            ))}
          </ul>
        )}
        <p className="field-hint">{t("gov.reflectionHint")}</p>
      </section>

      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon blue">
            <Gavel size={16} />
          </div>
          <div>
            <h2>{t("gov.capabilitiesTitle")}</h2>
            <p>{t("gov.capabilitiesSub")}</p>
          </div>
        </div>
        {capabilities.length === 0 ? (
          <p className="field-hint">{t("gov.noCapabilities")}</p>
        ) : (
          <ul className="knowledge-board">
            {capabilities.map((item) => (
              <li key={item.id}>
                <div>
                  <b>{item.tag}</b>
                  <p>{item.description}</p>
                </div>
                <span className={`memory-state ${item.status}`}>
                  {item.status === "active"
                    ? t("gov.capabilityActive")
                    : t("gov.capabilityRetired")}
                </span>
              </li>
            ))}
          </ul>
        )}
        <form
          className="knowledge-form"
          onSubmit={(event) => {
            event.preventDefault();
            void run(async () => {
              await api.groupCapabilities(group.id, {
                tag: capability.tag.trim(),
                description: capability.description.trim(),
              });
              setCapability({ tag: "", description: "" });
            });
          }}
        >
          <label htmlFor="capability-tag">{t("gov.tagLabel")}</label>
          <input
            id="capability-tag"
            required
            maxLength={100}
            value={capability.tag}
            onChange={(event) =>
              setCapability((current) => ({
                ...current,
                tag: event.target.value,
              }))
            }
          />
          <label htmlFor="capability-description">
            {t("gov.descriptionLabel")}
          </label>
          <textarea
            id="capability-description"
            rows={2}
            required
            value={capability.description}
            onChange={(event) =>
              setCapability((current) => ({
                ...current,
                description: event.target.value,
              }))
            }
          />
          <button
            className="secondary-button"
            type="submit"
            disabled={
              busy || !capability.tag.trim() || !capability.description.trim()
            }
          >
            <Plus size={14} /> {t("gov.registerCapability")}
          </button>
        </form>
      </section>
    </div>
  );
}
