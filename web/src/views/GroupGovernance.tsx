import { useCallback, useEffect, useState } from "react";
import { Check, Gavel, Plus, RefreshCw, Sparkles, X } from "lucide-react";
import { api } from "../lib/api";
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
export function GroupGovernance({
  group,
  onError,
}: {
  group: Group;
  onError: (message: string) => void;
}) {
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
      onError(error instanceof Error ? error.message : "无法载入小组治理");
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
      onError(error instanceof Error ? error.message : "操作失败");
    } finally {
      setBusy(false);
    }
  };

  if (loading) return <p className="field-hint">正在读取治理状态…</p>;

  return (
    <div className="group-knowledge">
      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon blue">
            <Gavel size={16} />
          </div>
          <div>
            <h2>提案</h2>
            <p>成员提出的变更，由负责人或你决定</p>
          </div>
          <button
            className="icon-button"
            aria-label="刷新治理状态"
            onClick={() => void refresh()}
            disabled={busy}
          >
            <RefreshCw size={15} />
          </button>
        </div>
        {proposals.length === 0 ? (
          <p className="field-hint">还没有提案。</p>
        ) : (
          <ul className="knowledge-board">
            {proposals.map((proposal) => (
              <li key={proposal.id}>
                <div>
                  <b>{proposal.title}</b>
                  <p>{proposal.body}</p>
                  <span className={`memory-state ${proposal.status}`}>
                    {proposal.status === "open"
                      ? "待决"
                      : proposal.status === "accepted"
                        ? "已采纳"
                        : proposal.status === "rejected"
                          ? "已拒绝"
                          : proposal.status}
                  </span>
                  {proposal.decision && <p>决定：{proposal.decision}</p>}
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
                      <Check size={13} /> 采纳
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
                      <X size={13} /> 拒绝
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
          <label htmlFor="proposal-title">提案标题</label>
          <input
            id="proposal-title"
            required
            maxLength={200}
            value={draft.title}
            onChange={(event) =>
              setDraft((current) => ({ ...current, title: event.target.value }))
            }
          />
          <label htmlFor="proposal-body">内容</label>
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
            <Plus size={14} /> 提交提案
          </button>
        </form>
      </section>

      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon violet">
            <Sparkles size={16} />
          </div>
          <div>
            <h2>反思</h2>
            <p>按成果复盘的记录与策略提案</p>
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
              允许该小组自动反思（每日上限 {control.daily_run_limit} 次，消耗
              模型额度）
            </span>
          </label>
        )}
        {reflections.length === 0 ? (
          <p className="field-hint">还没有反思记录。</p>
        ) : (
          <ul className="knowledge-board">
            {reflections.map((reflection) => (
              <li key={reflection.id}>
                <div>
                  <b>{reflection.trigger}</b>
                  <p>{reflection.result || "尚无结果"}</p>
                  <span className={`memory-state ${reflection.status}`}>
                    {reflection.status}
                  </span>
                </div>
              </li>
            ))}
          </ul>
        )}
        <p className="field-hint">
          策略提案由反思产出，采纳后才会改变小组运行策略。
        </p>
      </section>

      <section className="settings-card">
        <div className="settings-card-head">
          <div className="context-icon blue">
            <Gavel size={16} />
          </div>
          <div>
            <h2>能力目录</h2>
            <p>供其他小组发现与委托的能力描述</p>
          </div>
        </div>
        {capabilities.length === 0 ? (
          <p className="field-hint">还没有公开能力。</p>
        ) : (
          <ul className="knowledge-board">
            {capabilities.map((item) => (
              <li key={item.id}>
                <div>
                  <b>{item.tag}</b>
                  <p>{item.description}</p>
                </div>
                <span className={`memory-state ${item.status}`}>
                  {item.status === "active" ? "有效" : "已撤销"}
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
          <label htmlFor="capability-tag">能力标签</label>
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
          <label htmlFor="capability-description">描述</label>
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
            <Plus size={14} /> 登记能力
          </button>
        </form>
      </section>
    </div>
  );
}
