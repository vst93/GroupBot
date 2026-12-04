import { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  Check,
  CircleCheck,
  Pause,
  Play,
  Plus,
  RefreshCw,
  ShieldCheck,
  Square,
} from "lucide-react";
import { api } from "../lib/api";
import { ArtifactTestReceipt } from "./ArtifactTestReceipt";
import { ArtifactFileCheck } from "./ArtifactFileCheck";
import { GoalRunPolicy } from "./GoalRunPolicy";
import type {
  ApprovalRequest,
  Artifact,
  Drive,
  DriveSelection,
  Goal,
  Group,
  GroupControl,
  Member,
  NativeAutonomyPolicy,
  Mission,
  SchedulerJob,
  Task,
} from "../lib/types";

export function GoalsManager({
  groups,
  onError,
  initialGroupId,
}: {
  groups: Group[];
  onError: (message: string) => void;
  initialGroupId?: string;
}) {
  const [groupID, setGroupID] = useState(initialGroupId || groups[0]?.id || "");
  useEffect(() => {
    if (groups.length)
      setGroupID((current) =>
        groups.some((group) => group.id === current) ? current : groups[0].id,
      );
  }, [groups]);
  const [goals, setGoals] = useState<Goal[]>([]);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [mission, setMission] = useState<Mission | null>(null);
  const [missionTitle, setMissionTitle] = useState("");
  const [missionDescription, setMissionDescription] = useState("");
  const [members, setMembers] = useState<Member[]>([]);
  const [jobs, setJobs] = useState<SchedulerJob[]>([]);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [approvals, setApprovals] = useState<ApprovalRequest[]>([]);
  const [control, setControl] = useState<GroupControl | null>(null);
  const [nativeAutonomy, setNativeAutonomy] =
    useState<NativeAutonomyPolicy | null>(null);
  const [selectedGoal, setSelectedGoal] = useState("");
  const [selectedAgent, setSelectedAgent] = useState("");
  const [drive, setDrive] = useState<Drive | null>(null);
  const [driveLevel, setDriveLevel] = useState(0);
  const [driveFocus, setDriveFocus] = useState("");
  const [driveEnabled, setDriveEnabled] = useState(true);
  const [driveSelection, setDriveSelection] = useState<DriveSelection | null>(
    null,
  );
  const [driveChecking, setDriveChecking] = useState(false);
  const [title, setTitle] = useState("");
  const [objective, setObjective] = useState("");
  const [criteria, setCriteria] = useState("");
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!groups.some((g) => g.id === groupID)) setGroupID(groups[0]?.id ?? "");
  }, [groupID, groups]);
  const refresh = useCallback(async () => {
    if (!groupID) {
      setGoals([]);
      setTasks([]);
      setMission(null);
      setMembers([]);
      setJobs([]);
      setArtifacts([]);
      setApprovals([]);
      setControl(null);
      setNativeAutonomy(null);
      setDriveSelection(null);
      return;
    }
    setLoading(true);
    setError("");
    try {
      const selectedGroup = groups.find((group) => group.id === groupID);
      const [
        nextGoals,
        nextMission,
        nextMembers,
        nextJobs,
        nextArtifacts,
        nextApprovals,
        nextControl,
        nextTasks,
        nextNativeAutonomy,
      ] = await Promise.all([
        api.goals(groupID),
        api.mission(groupID),
        api.members(groupID),
        api.jobs(groupID),
        api.artifacts(groupID),
        api.approvals(groupID),
        api.groupControl(groupID),
        api.tasks(groupID),
        selectedGroup?.native
          ? api.nativeAutonomyPolicy(groupID)
          : Promise.resolve(null),
      ]);
      setGoals(nextGoals);
      setTasks(nextTasks);
      setMission(nextMission);
      setMembers(nextMembers.filter((m) => !m.archived));
      setJobs(nextJobs);
      setArtifacts(nextArtifacts);
      setApprovals(nextApprovals);
      setControl(nextControl);
      setNativeAutonomy(nextNativeAutonomy);
      setSelectedGoal((current) =>
        nextGoals.some((g) => g.id === current)
          ? current
          : (nextGoals.find((g) => g.status === "active")?.id ?? ""),
      );
      setSelectedAgent((current) =>
        nextMembers.some((m) => m.agent_id === current && !m.archived)
          ? current
          : (nextMembers.find((m) => !m.archived)?.agent_id ?? ""),
      );
    } catch (e) {
      const message = e instanceof Error ? e.message : "目标工作区加载失败";
      setError(message);
      onError(message);
    } finally {
      setLoading(false);
    }
  }, [groupID, groups, onError]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  useEffect(() => {
    setDriveSelection(null);
  }, [groupID, selectedGoal, selectedAgent]);
  useEffect(() => {
    if (!selectedAgent) {
      setDrive(null);
      return;
    }
    let current = true;
    void api
      .drive(selectedAgent)
      .then((value) => {
        if (current) {
          setDrive(value);
          setDriveLevel(value.initiative_level);
          setDriveFocus(value.focus);
          setDriveEnabled(value.enabled);
        }
      })
      .catch((e) => {
        if (current) onError(e instanceof Error ? e.message : "无法载入 Drive");
      });
    return () => {
      current = false;
    };
  }, [selectedAgent, onError]);
  const act = async (fn: () => Promise<unknown>) => {
    setSaving(true);
    try {
      await fn();
      await refresh();
    } catch (e) {
      const message =
        e instanceof Error ? e.message : "操作失败，请检查状态后重试";
      setError(message);
      onError(message);
    } finally {
      setSaving(false);
    }
  };
  const checkDrive = async () => {
    if (!selectedGoal || !selectedAgent) return;
    setDriveChecking(true);
    setError("");
    try {
      setDriveSelection(await api.driveCandidate(selectedGoal, selectedAgent));
    } catch (e) {
      const message = e instanceof Error ? e.message : "无法读取 Drive 候选";
      setError(message);
      onError(message);
    } finally {
      setDriveChecking(false);
    }
  };
  const createGoal = () =>
    void act(async () => {
      const acceptance_criteria = criteria
        .split("\n")
        .map((x) => x.trim())
        .filter(Boolean);
      if (!title.trim() || !objective.trim() || !acceptance_criteria.length)
        throw new Error("请填写目标、说明和至少一条验收标准。");
      await api.createGoal(groupID, {
        title: title.trim(),
        objective: objective.trim(),
        acceptance_criteria,
        ...(mission ? { mission_id: mission.id } : {}),
      });
      setTitle("");
      setObjective("");
      setCriteria("");
    });
  const currentGoal = goals.find((g) => g.id === selectedGoal);
  const canComplete = (goal: Goal) => {
    const associated = tasks.filter((task) => task.goal_id === goal.id);
    return (
      associated.length > 0 &&
      associated.every(
        (task) =>
          task.status === "completed" &&
          artifacts.some(
            (artifact) =>
              artifact.task_id === task.id && artifact.status === "approved",
          ),
      )
    );
  };
  const stateLabel = (value: string) =>
    ({
      draft: "草稿",
      active: "进行中",
      paused: "已暂停",
      cancelled: "已取消",
      completed: "已完成",
      needs_review: "待复核",
      queued: "排队中",
      leased: "租约中",
      waiting: "等待成员",
      failed: "失败",
      interrupted: "中断",
      submitted: "待审核",
      approved: "已批准",
      rejected: "已拒绝",
      pending: "待处理",
      expired: "已过期",
    })[value] ?? value;
  return (
    <div className="goal-manager">
      <div className="section-intro">
        <div>
          <h2>目标与运行控制</h2>
          <p>
            只在明确入队时启动一次协作 Run；审批记录本身不会执行动作或扩大权限。
          </p>
        </div>
        <button
          className="secondary-button"
          onClick={() => void refresh()}
          disabled={loading}
        >
          <RefreshCw size={15} /> 刷新
        </button>
      </div>
      {error && (
        <div className="error-banner" role="alert">
          <AlertTriangle size={16} />
          <span>{error}</span>
          <button
            className="icon-button"
            aria-label="关闭错误"
            onClick={() => setError("")}
          >
            ×
          </button>
        </div>
      )}
      {groups.length === 0 ? (
        <div className="management-empty">
          <CircleCheck size={24} />
          <b>先创建一个小组</b>
          <span>Mission、Goal 和调度任务均属于一个小组。</span>
        </div>
      ) : (
        <>
          <div className="goal-toolbar">
            <label>
              小组
              <select
                value={groupID}
                onChange={(e) => setGroupID(e.target.value)}
              >
                {groups.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name}
                  </option>
                ))}
              </select>
            </label>
            {control && (
              <div className={`group-control-state ${control.execution_state}`}>
                <span aria-hidden="true" />
                {control.execution_state === "running"
                  ? "接受新工作"
                  : control.execution_state === "paused"
                    ? "已暂停"
                    : "紧急停止"}
              </div>
            )}
          </div>
          <section className="goal-control-card mission-card">
            <div>
              <h3>{mission ? `Mission · ${mission.title}` : "可选 Mission"}</h3>
              <p>
                {mission
                  ? mission.description || "小组长期方向"
                  : "为小组设定长期方向；不设置 Mission 也可以使用 Goals。"}
              </p>
            </div>
            {!mission && (
              <form
                className="mission-create"
                onSubmit={(e) => {
                  e.preventDefault();
                  void act(async () => {
                    await api.createMission(groupID, {
                      title: missionTitle.trim(),
                      description: missionDescription.trim(),
                    });
                    setMissionTitle("");
                    setMissionDescription("");
                  });
                }}
              >
                <input
                  aria-label="Mission 名称"
                  value={missionTitle}
                  onChange={(e) => setMissionTitle(e.target.value)}
                  placeholder="长期方向"
                  maxLength={300}
                  required
                />
                <input
                  aria-label="Mission 说明"
                  value={missionDescription}
                  onChange={(e) => setMissionDescription(e.target.value)}
                  placeholder="可选说明"
                  maxLength={8000}
                />
                <button className="secondary-button" disabled={saving}>
                  <Plus size={14} /> 创建 Mission
                </button>
              </form>
            )}
          </section>
          {control && (
            <section
              className="goal-control-card"
              aria-labelledby="control-heading"
            >
              <div>
                <h3 id="control-heading">小组运行控制</h3>
                <p>
                  {control.stop_reason ||
                    "暂停会取消未开始的 Job；停止会取消 Run 并等待 Worker 退出。"}
                </p>
              </div>
              <div className="goal-action-row">
                {control.execution_state === "running" ? (
                  <>
                    <button
                      className="secondary-button"
                      disabled={saving}
                      onClick={() =>
                        void act(() =>
                          api.setGroupControl(
                            groupID,
                            control,
                            "paused",
                            "Owner requested pause",
                          ),
                        )
                      }
                    >
                      <Pause size={15} /> 暂停新工作
                    </button>
                    <button
                      className="danger-button"
                      disabled={saving}
                      onClick={() => {
                        if (
                          window.confirm(
                            "紧急停止将取消本组正在执行的 Run，并且不能通过此页面恢复。继续？",
                          )
                        )
                          void act(() =>
                            api.setGroupControl(
                              groupID,
                              control,
                              "stopped",
                              "Owner emergency stop",
                            ),
                          );
                      }}
                    >
                      <Square size={14} /> 紧急停止
                    </button>
                  </>
                ) : control.execution_state === "paused" ? (
                  <button
                    className="primary-button"
                    disabled={saving}
                    onClick={() =>
                      void act(() =>
                        api.setGroupControl(
                          groupID,
                          control,
                          "running",
                          "Owner resumed group",
                        ),
                      )
                    }
                  >
                    <Play size={15} /> 恢复接单
                  </button>
                ) : (
                  <span className="goal-stop-note">
                    已紧急停止。普通恢复不可用，请先人工核对运行状态。
                  </span>
                )}
              </div>
            </section>
          )}
          <div className="goal-columns">
            {nativeAutonomy && (
              <section className="settings-card native-autonomy-card">
                <div className="settings-card-head">
                  <div className="context-icon blue">
                    <ShieldCheck size={16} />
                  </div>
                  <div>
                    <h2>Native 受监督自治</h2>
                    <p>默认关闭。开启后只允许绑定 Goal 或 Task 的后台 Job 进入 Claim。</p>
                  </div>
                </div>
                <label className="native-autonomy-toggle">
                  <input
                    type="checkbox"
                    checked={nativeAutonomy.enabled}
                    disabled={saving}
                    onChange={(event) =>
                      void act(() =>
                        api.setNativeAutonomyPolicy(
                          groupID,
                          nativeAutonomy,
                          event.target.checked,
                        ),
                      )
                    }
                  />
                  <span>
                    <strong>
                      {nativeAutonomy.enabled ? "已允许后台 Claim" : "保持手动模式"}
                    </strong>
                    <small>
                      Goal/Task 预算、失败退避、无进展 Watchdog、暂停/停止、native fencing 和 settlement barrier 仍然生效。
                    </small>
                  </span>
                </label>
                <p className="goal-muted">
                  关闭策略不会终止已经租约中的工作；它会阻止后续 Native Job Claim。每次变更都会记录 Owner 审计事件。
                </p>
              </section>
            )}
            <section className="settings-card">
              <div className="settings-card-head">
                <div className="context-icon blue">
                  <ShieldCheck size={16} />
                </div>
                <div>
                  <h2>Agent Drive</h2>
                  <p>L0–L3 是配置偏好；目前不会自行创建周期工作或提高权限</p>
                </div>
              </div>
              {!members.length ? (
                <p className="goal-muted">当前小组没有可配置成员。</p>
              ) : (
                <>
                  <label className="goal-select-label">
                    小组成员
                    <select
                      value={selectedAgent}
                      onChange={(e) => setSelectedAgent(e.target.value)}
                    >
                      {members.map((member) => (
                        <option key={member.agent_id} value={member.agent_id}>
                          {member.name}
                        </option>
                      ))}
                    </select>
                  </label>
                  {drive && (
                    <form
                      className="goal-create-form"
                      onSubmit={(e) => {
                        e.preventDefault();
                        void act(async () => {
                          const updated = await api.updateDrive(selectedAgent, {
                            expected_revision: drive.revision,
                            initiative_level: driveLevel,
                            focus: driveFocus,
                            enabled: driveEnabled,
                          });
                          setDrive(updated);
                        });
                      }}
                    >
                      <label>
                        主动性
                        <select
                          value={driveLevel}
                          onChange={(e) =>
                            setDriveLevel(Number(e.target.value))
                          }
                        >
                          <option value={0}>L0 · 被动响应</option>
                          <option value={1}>L1 · 定期检查（当前未调度）</option>
                          <option value={2}>L2 · 主动发现（当前未调度）</option>
                          <option value={3}>
                            L3 · 授权内自主行动（当前未启用）
                          </option>
                        </select>
                      </label>
                      <label>
                        关注方向
                        <textarea
                          value={driveFocus}
                          onChange={(e) => setDriveFocus(e.target.value)}
                          maxLength={2000}
                          rows={3}
                        />
                      </label>
                      <label className="drive-enabled">
                        <input
                          type="checkbox"
                          checked={driveEnabled}
                          onChange={(e) => setDriveEnabled(e.target.checked)}
                        />
                        允许未来阶段使用此 Drive 设置（不授予工具权限）
                      </label>
                      <button className="secondary-button" disabled={saving}>
                        <Check size={14} /> 保存 Drive 配置
                      </button>
                    </form>
                  )}
                </>
              )}
            </section>
            <section className="settings-card">
              <div className="settings-card-head">
                <div className="context-icon blue">
                  <CircleCheck size={16} />
                </div>
                <div>
                  <h2>Goals</h2>
                  <p>每个目标必须具备可验证的验收标准</p>
                </div>
              </div>
              <form
                className="goal-create-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  createGoal();
                }}
              >
                <label>
                  目标名称
                  <input
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    maxLength={300}
                    required
                  />
                </label>
                <label>
                  目标说明
                  <textarea
                    value={objective}
                    onChange={(e) => setObjective(e.target.value)}
                    maxLength={8000}
                    required
                    rows={3}
                  />
                </label>
                <label>
                  验收标准 <span>每行一条</span>
                  <textarea
                    value={criteria}
                    onChange={(e) => setCriteria(e.target.value)}
                    maxLength={8000}
                    required
                    rows={3}
                  />
                </label>
                <button
                  className="primary-button"
                  disabled={!groupID || saving}
                >
                  <Plus size={15} /> 创建草稿
                </button>
              </form>
              {loading ? (
                <div className="management-empty">
                  <span className="spinner" />
                  正在加载目标…
                </div>
              ) : goals.length === 0 ? (
                <div className="goal-empty">
                  还没有目标。创建草稿后，可在检查边界和验收条件后显式启动。
                </div>
              ) : (
                <div className="goal-list">
                  {goals.map((g) => (
                    <article
                      className={
                        g.id === selectedGoal
                          ? "goal-item selected"
                          : "goal-item"
                      }
                      key={g.id}
                    >
                      <button
                        className="goal-select"
                        onClick={() => setSelectedGoal(g.id)}
                      >
                        <span>
                          <strong>{g.title}</strong>
                          <small>{g.objective}</small>
                        </span>
                        <em className={`status-pill ${g.status}`}>
                          {stateLabel(g.status)}
                        </em>
                      </button>
                      {g.id === selectedGoal && (
                        <div className="goal-item-actions">
                          {g.status === "draft" && (
                            <button
                              className="primary-button"
                              disabled={saving}
                              onClick={() =>
                                void act(() => api.transitionGoal(g, "start"))
                              }
                            >
                              <Play size={14} /> 启动
                            </button>
                          )}
                          {g.status === "active" && (
                            <>
                              <button
                                className="secondary-button"
                                disabled={saving}
                                onClick={() =>
                                  void act(() => api.transitionGoal(g, "pause"))
                                }
                              >
                                <Pause size={14} /> 暂停目标
                              </button>
                              <button
                                className="secondary-button"
                                disabled={saving || !canComplete(g)}
                                title={
                                  !canComplete(g)
                                    ? "完成目标需要所有关联任务已完成，并且每项任务至少有一个已审核通过的 Artifact。"
                                    : undefined
                                }
                                onClick={() =>
                                  void act(() =>
                                    api.transitionGoal(g, "complete"),
                                  )
                                }
                              >
                                <Check size={14} /> 完成目标
                              </button>
                              <button
                                className="text-button danger-text"
                                disabled={saving}
                                onClick={() => {
                                  if (
                                    window.confirm(
                                      "取消目标会关闭未开始的任务，此操作不可撤销。继续？",
                                    )
                                  )
                                    void act(() =>
                                      api.transitionGoal(g, "cancel"),
                                    );
                                }}
                              >
                                取消
                              </button>
                            </>
                          )}
                          {g.status === "paused" && (
                            <>
                              <button
                                className="primary-button"
                                disabled={saving}
                                onClick={() =>
                                  void act(() =>
                                    api.transitionGoal(g, "resume"),
                                  )
                                }
                              >
                                <Play size={14} /> 恢复
                              </button>
                              <button
                                className="text-button danger-text"
                                disabled={saving}
                                onClick={() => {
                                  if (window.confirm("取消这个目标？"))
                                    void act(() =>
                                      api.transitionGoal(g, "cancel"),
                                    );
                                }}
                              >
                                取消
                              </button>
                            </>
                          )}
                        </div>
                      )}
                    </article>
                  ))}
                </div>
              )}
            </section>
            <section className="settings-card">
              <div className="settings-card-head">
                <div className="context-icon blue">
                  <ShieldCheck size={16} />
                </div>
                <div>
                  <h2>Drive 受控触发</h2>
                  <p>先查看候选，再由 Owner 核对快照并明确入队；不会因 Drive 配置自动运行。</p>
                </div>
              </div>
              <button
                className="secondary-button"
                disabled={
                  !currentGoal ||
                  currentGoal.status !== "active" ||
                  !selectedAgent ||
                  driveChecking ||
                  saving
                }
                onClick={() => void checkDrive()}
              >
                <RefreshCw size={15} />
                {driveChecking ? "正在检查候选…" : "查看 Drive 候选"}
              </button>
              {driveSelection && (
                <div className="goal-job-list">
                  {driveSelection.candidate ? (
                    <div className="goal-row">
                      <span>
                        <strong>{driveSelection.candidate.title}</strong>
                        <small>候选任务 · {driveSelection.candidate.task_id}</small>
                      </span>
                      <button
                        className="primary-button"
                        disabled={saving}
                        onClick={() =>
                          void act(async () => {
                            await api.dispatchDriveCandidate(
                              selectedGoal,
                              selectedAgent,
                              driveSelection.candidate!,
                            );
                            setDriveSelection(null);
                          })
                        }
                      >
                        <Check size={14} /> 核对并入队一次
                      </button>
                    </div>
                  ) : (
                    <p className="goal-muted">
                      当前没有可安全入队的候选（{driveSelection.reason}）。
                    </p>
                  )}
                </div>
              )}
            </section>
            <section className="settings-card">
              <div className="settings-card-head">
                <div className="context-icon blue">
                  <Play size={16} />
                </div>
                <div>
                  <h2>明确调度</h2>
                  <p>每次创建只会排队一次，不会自动循环运行</p>
                </div>
              </div>
              <label className="goal-select-label">
                活动目标
                <select
                  value={selectedGoal}
                  onChange={(e) => setSelectedGoal(e.target.value)}
                >
                  <option value="">选择活动目标</option>
                  {goals
                    .filter((g) => g.status === "active")
                    .map((g) => (
                      <option value={g.id} key={g.id}>
                        {g.title}
                      </option>
                    ))}
                </select>
              </label>
              <label className="goal-select-label">
                负责 Agent
                <select
                  value={selectedAgent}
                  onChange={(e) => setSelectedAgent(e.target.value)}
                >
                  {members.map((m) => (
                    <option value={m.agent_id} key={m.agent_id}>
                      {m.name}
                    </option>
                  ))}
                </select>
              </label>
              <button
                className="primary-button"
                disabled={
                  !currentGoal ||
                  !selectedAgent ||
                  !control ||
                  control.execution_state !== "running" ||
                  saving
                }
                onClick={() =>
                  void act(() =>
                    api.createJob(groupID, {
                      goal_id: currentGoal!.id,
                      agent_id: selectedAgent,
                      event_key: `owner-${crypto.randomUUID()}`,
                      payload: {
                        request:
                          "请检查目标验收标准、查看关联任务，并仅在授权范围内推进；不得自报独立验证。",
                      },
                    }),
                  )
                }
              >
                <Plus size={15} /> 入队一次协作 Run
              </button>
              <div className="goal-job-list">
                {jobs.length === 0 ? (
                  <p className="goal-muted">暂无调度记录。</p>
                ) : (
                  jobs
                    .slice()
                    .reverse()
                    .slice(0, 8)
                    .map((job) => (
                      <div className="goal-row" key={job.id}>
                        <span>{job.event_key}</span>
                        <em className={`status-pill ${job.status}`}>
                          {stateLabel(job.status)}
                        </em>
                        {(job.status === "queued" ||
                          job.status === "waiting") && (
                          <button
                            className="text-button danger-text"
                            disabled={saving}
                            onClick={() => {
                              if (window.confirm("取消这条尚未完成的调度？"))
                                void act(() => api.cancelJob(job.id));
                            }}
                          >
                            取消调度
                          </button>
                        )}
                        {job.status === "interrupted" &&
                          job.error_code === "lease_expired" && (
                            <button
                              className="text-button"
                              disabled={saving}
                              onClick={() => {
                                if (
                                  window.confirm(
                                    "这会使用相同 scheduler Job 幂等键重新核对投递：若原 Run 已持久化，将复用该 Run；不会盲目重放模型副作用。继续？",
                                  )
                                )
                                  void act(() => api.resolveExpiredJob(job));
                              }}
                            >
                              核对并恢复投递
                            </button>
                          )}
                      </div>
                    ))
                )}
              </div>
            </section>
          </div>
          {currentGoal &&
            (currentGoal.status === "draft" ||
              currentGoal.status === "active" ||
              currentGoal.status === "paused") && (
              <div className="goal-columns">
                <GoalRunPolicy goalId={currentGoal.id} onError={onError} />
              </div>
            )}
          <div className="goal-columns">
            <section className="settings-card">
              <div className="settings-card-head">
                <div className="context-icon blue">
                  <ShieldCheck size={16} />
                </div>
                <div>
                  <h2>成果证据</h2>
                  <p>Agent 提交内容为声明；owner 审核并决定是否采纳</p>
                </div>
              </div>
              {artifacts.length === 0 ? (
                <p className="goal-muted">
                  暂无 Artifact。关联 Goal 的 Task 需要提交 Artifact
                  才可完成；Goal 完成还要求每项任务至少有一个已批准 Artifact。
                </p>
              ) : (
                artifacts
                  .slice()
                  .reverse()
                  .map((a) => (
                    <article className="review-card" key={a.id}>
                      <div className="goal-row">
                        <strong>{a.title}</strong>
                        <em className={`status-pill ${a.status}`}>
                          {stateLabel(a.status)}
                        </em>
                      </div>
                      <p>{a.summary}</p>
                      <small>
                        {a.kind} · Task {a.task_id.slice(0, 8)} · Run{" "}
                        {a.source_run_id.slice(0, 8)}
                        {a.uri ? ` · ${a.uri}` : ""}
                      </small>
                      {a.version && (
                        <p className="artifact-test-version">
                          成果版本 · <code>{a.version}</code>
                        </p>
                      )}
                      {a.status === "submitted" &&
                        tasks.some(
                          (t) => t.id === a.task_id && t.required_check,
                        ) && <ArtifactFileCheck artifactId={a.id} />}
                      {a.status === "submitted" &&
                        tasks.some(
                          (t) => t.id === a.task_id && t.required_test,
                        ) && <ArtifactTestReceipt artifactId={a.id} />}
                      {a.status === "rejected" && (
                        <button
                          className="secondary-button"
                          disabled={saving}
                          onClick={() =>
                            void act(() => api.resolveTask(a.task_id, "reset"))
                          }
                        >
                          重置任务并重新提交
                        </button>
                      )}
                      {a.status === "submitted" && (
                        <div className="goal-action-row">
                          <button
                            className="primary-button"
                            disabled={saving}
                            onClick={() =>
                              void act(() =>
                                api.reviewArtifact(
                                  a,
                                  "approve",
                                  "Owner reviewed the cited artifact.",
                                ),
                              )
                            }
                          >
                            <Check size={14} /> 审核通过
                          </button>
                          <button
                            className="secondary-button"
                            disabled={saving}
                            onClick={() =>
                              void act(() =>
                                api.reviewArtifact(
                                  a,
                                  "reject",
                                  "Evidence was not sufficient; please revise.",
                                ),
                              )
                            }
                          >
                            退回
                          </button>
                        </div>
                      )}
                    </article>
                  ))
              )}
            </section>
            <section className="settings-card">
              <div className="settings-card-head">
                <div className="context-icon blue">
                  <ShieldCheck size={16} />
                </div>
                <div>
                  <h2>审批收件箱</h2>
                  <p>批准只记录授权决策，不会执行请求或授予新权限</p>
                </div>
              </div>
              {approvals.filter((x) => x.status === "pending").length === 0 &&
              approvals.filter((x) => x.status === "approved").length === 0 ? (
                <p className="goal-muted">没有待处理审批。</p>
              ) : (
                approvals
                  .filter((x) => x.status === "pending" || x.status === "approved")
                  .map((a) => (
                    <article className="review-card" key={a.id}>
                      <div className="goal-row">
                        <strong>{a.action}</strong>
                        <em className={`status-pill ${a.status}`}>
                          {a.status === "pending" ? "待处理" : "已批准"}
                        </em>
                      </div>
                      <p>{a.rationale}</p>
                      <pre>{JSON.stringify(a.arguments, null, 2)}</pre>
                      <small>
                        Run {a.source_run_id.slice(0, 8)} · 参数摘要{" "}
                        {a.arguments_hash.slice(0, 12)}
                      </small>
                      <div className="goal-action-row">
                        {a.status === "pending" ? (
                          <>
                            <button
                              className="primary-button"
                              disabled={saving}
                              onClick={() =>
                                void act(() =>
                                  api.reviewApproval(
                                    a,
                                    "approve",
                                    "Owner approved this exact proposal; execution remains separately bound.",
                                  ),
                                )
                              }
                            >
                              <Check size={14} /> 批准提案
                            </button>
                            <button
                              className="secondary-button"
                              disabled={saving}
                              onClick={() =>
                                void act(() =>
                                  api.reviewApproval(
                                    a,
                                    "reject",
                                    "Owner rejected this proposal.",
                                  ),
                                )
                              }
                            >
                              拒绝
                            </button>
                          </>
                        ) : (
                          <button
                            className="secondary-button"
                            disabled={saving}
                            onClick={() =>
                              void act(() =>
                                api.revokeApproval(
                                  a,
                                  "Owner revoked this authorization before external execution.",
                                ),
                              )
                            }
                          >
                            撤销授权
                          </button>
                        )}
                      </div>
                    </article>
                  ))
              )}
            </section>
          </div>
        </>
      )}
    </div>
  );
}
