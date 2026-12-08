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
import { usePreferences } from "../lib/prefs";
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
  const { t } = usePreferences();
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
      const message = e instanceof Error ? e.message : t("goal.loadFailed");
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
        if (current)
          onError(e instanceof Error ? e.message : t("goal.driveLoadFailed"));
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
      const message = e instanceof Error ? e.message : t("goal.actionFailed");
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
      const message =
        e instanceof Error ? e.message : t("goal.driveCandidateFailed");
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
        throw new Error(t("goal.formIncomplete"));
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
  // The dictionary covers the states the service emits; anything else is shown
  // verbatim instead of being hidden behind a made-up label.
  const knownStates = [
    "draft",
    "active",
    "paused",
    "cancelled",
    "completed",
    "needs_review",
    "queued",
    "leased",
    "waiting",
    "failed",
    "interrupted",
    "submitted",
    "approved",
    "rejected",
    "pending",
    "expired",
  ];
  const stateLabel = (value: string) =>
    knownStates.includes(value) ? t(`goal.state.${value}`) : value;
  return (
    <div className="goal-manager">
      <div className="section-intro">
        <div>
          <h2>{t("goal.title")}</h2>
          <p>{t("goal.intro")}</p>
        </div>
        <button
          className="secondary-button"
          onClick={() => void refresh()}
          disabled={loading}
        >
          <RefreshCw size={15} /> {t("goal.refresh")}
        </button>
      </div>
      {error && (
        <div className="error-banner" role="alert">
          <AlertTriangle size={16} />
          <span>{error}</span>
          <button
            className="icon-button"
            aria-label={t("goal.closeError")}
            onClick={() => setError("")}
          >
            ×
          </button>
        </div>
      )}
      {groups.length === 0 ? (
        <div className="management-empty">
          <CircleCheck size={24} />
          <b>{t("goal.needGroup")}</b>
          <span>{t("goal.needGroupHint")}</span>
        </div>
      ) : (
        <>
          <div className="goal-toolbar">
            <label>
              {t("goal.groupLabel")}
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
                  ? t("goal.controlRunning")
                  : control.execution_state === "paused"
                    ? t("goal.controlPaused")
                    : t("goal.controlStopped")}
              </div>
            )}
          </div>
          <section className="goal-control-card mission-card">
            <div>
              <h3>
                {mission
                  ? `Mission · ${mission.title}`
                  : t("goal.missionOptional")}
              </h3>
              <p>
                {mission
                  ? mission.description || t("goal.missionFallback")
                  : t("goal.missionHint")}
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
                  aria-label={t("goal.missionName")}
                  value={missionTitle}
                  onChange={(e) => setMissionTitle(e.target.value)}
                  placeholder={t("goal.missionPlaceholder")}
                  maxLength={300}
                  required
                />
                <input
                  aria-label={t("goal.missionDescription")}
                  value={missionDescription}
                  onChange={(e) => setMissionDescription(e.target.value)}
                  placeholder={t("goal.missionDescriptionPlaceholder")}
                  maxLength={8000}
                />
                <button className="secondary-button" disabled={saving}>
                  <Plus size={14} /> {t("goal.createMission")}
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
                <h3 id="control-heading">{t("goal.runControl")}</h3>
                <p>{control.stop_reason || t("goal.pauseHint")}</p>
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
                      <Pause size={15} /> {t("goal.pauseNew")}
                    </button>
                    <button
                      className="danger-button"
                      disabled={saving}
                      onClick={() => {
                        if (window.confirm(t("goal.stopConfirm")))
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
                      <Square size={14} /> {t("goal.stop")}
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
                    <Play size={15} /> {t("goal.resumeAccepting")}
                  </button>
                ) : (
                  <span className="goal-stop-note">
                    {t("goal.stoppedNote")}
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
                    <h2>{t("goal.autonomyTitle")}</h2>
                    <p>{t("goal.autonomySub")}</p>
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
                      {nativeAutonomy.enabled
                        ? t("goal.autonomyAllowed")
                        : t("goal.autonomyManual")}
                    </strong>
                    <small>{t("goal.autonomyStillApplies")}</small>
                  </span>
                </label>
                <p className="goal-muted">{t("goal.autonomyOffNote")}</p>
              </section>
            )}
            <section className="settings-card">
              <div className="settings-card-head">
                <div className="context-icon blue">
                  <ShieldCheck size={16} />
                </div>
                <div>
                  <h2>{t("goal.driveTitleCard")}</h2>
                  <p>{t("goal.levelsNote")}</p>
                </div>
              </div>
              {!members.length ? (
                <p className="goal-muted">{t("goal.noMembers")}</p>
              ) : (
                <>
                  <label className="goal-select-label">
                    {t("goal.members")}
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
                        {t("goal.initiative")}
                        <select
                          value={driveLevel}
                          onChange={(e) =>
                            setDriveLevel(Number(e.target.value))
                          }
                        >
                          <option value={0}>{t("goal.level0")}</option>
                          <option value={1}>{t("goal.level1")}</option>
                          <option value={2}>{t("goal.level2")}</option>
                          <option value={3}>{t("goal.level3")}</option>
                        </select>
                      </label>
                      <label>
                        {t("goal.focus")}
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
                        {t("goal.driveAllow")}
                      </label>
                      <button className="secondary-button" disabled={saving}>
                        <Check size={14} /> {t("goal.saveDrive")}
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
                  <h2>{t("goal.goalsCard")}</h2>
                  <p>{t("goal.requireCriteria")}</p>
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
                  {t("goal.nameLabel")}
                  <input
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    maxLength={300}
                    required
                  />
                </label>
                <label>
                  {t("goal.descLabel")}
                  <textarea
                    value={objective}
                    onChange={(e) => setObjective(e.target.value)}
                    maxLength={8000}
                    required
                    rows={3}
                  />
                </label>
                <label>
                  {t("goal.criteriaLabel")}{" "}
                  <span>{t("goal.criteriaHint")}</span>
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
                  <Plus size={15} /> {t("goal.createDraft")}
                </button>
              </form>
              {loading ? (
                <div className="management-empty">
                  <span className="spinner" />
                  {t("goal.loading")}
                </div>
              ) : goals.length === 0 ? (
                <div className="goal-empty">{t("goal.empty")}</div>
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
                              <Play size={14} /> {t("goal.start")}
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
                                <Pause size={14} /> {t("goal.pause")}
                              </button>
                              <button
                                className="secondary-button"
                                disabled={saving || !canComplete(g)}
                                title={
                                  !canComplete(g)
                                    ? t("goal.completeHint")
                                    : undefined
                                }
                                onClick={() =>
                                  void act(() =>
                                    api.transitionGoal(g, "complete"),
                                  )
                                }
                              >
                                <Check size={14} /> {t("goal.complete")}
                              </button>
                              <button
                                className="text-button danger-text"
                                disabled={saving}
                                onClick={() => {
                                  if (window.confirm(t("goal.cancelConfirm")))
                                    void act(() =>
                                      api.transitionGoal(g, "cancel"),
                                    );
                                }}
                              >
                                {t("goal.cancel")}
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
                                <Play size={14} /> {t("goal.resume")}
                              </button>
                              <button
                                className="text-button danger-text"
                                disabled={saving}
                                onClick={() => {
                                  if (
                                    window.confirm(t("goal.cancelGoalConfirm"))
                                  )
                                    void act(() =>
                                      api.transitionGoal(g, "cancel"),
                                    );
                                }}
                              >
                                {t("goal.cancel")}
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
                  <h2>{t("goal.driveTitle")}</h2>
                  <p>{t("goal.driveSub")}</p>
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
                {driveChecking
                  ? t("goal.driveChecking")
                  : t("goal.driveCandidates")}
              </button>
              {driveSelection && (
                <div className="goal-job-list">
                  {driveSelection.candidate ? (
                    <div className="goal-row">
                      <span>
                        <strong>{driveSelection.candidate.title}</strong>
                        <small>
                          {t("goal.candidateTask", {
                            id: driveSelection.candidate.task_id,
                          })}
                        </small>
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
                        <Check size={14} /> {t("goal.enqueueOnce")}
                      </button>
                    </div>
                  ) : (
                    <p className="goal-muted">
                      {t("goal.noSafeCandidate", {
                        reason: driveSelection.reason,
                      })}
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
                  <h2>{t("goal.scheduleTitle")}</h2>
                  <p>{t("goal.scheduleSub")}</p>
                </div>
              </div>
              <label className="goal-select-label">
                {t("goal.activeGoal")}
                <select
                  value={selectedGoal}
                  onChange={(e) => setSelectedGoal(e.target.value)}
                >
                  <option value="">{t("goal.pickGoal")}</option>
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
                {t("goal.ownerAgent")}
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
                        request: t("goal.promptHint"),
                      },
                    }),
                  )
                }
              >
                <Plus size={15} /> {t("goal.enqueueRun")}
              </button>
              <div className="goal-job-list">
                {jobs.length === 0 ? (
                  <p className="goal-muted">{t("goal.noJobs")}</p>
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
                              if (window.confirm(t("goal.cancelJobConfirm")))
                                void act(() => api.cancelJob(job.id));
                            }}
                          >
                            {t("goal.cancelJob")}
                          </button>
                        )}
                        {job.status === "interrupted" &&
                          job.error_code === "lease_expired" && (
                            <button
                              className="text-button"
                              disabled={saving}
                              onClick={() => {
                                if (window.confirm(t("goal.reconcileConfirm")))
                                  void act(() => api.resolveExpiredJob(job));
                              }}
                            >
                              {t("goal.reconcileDelivery")}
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
                  <h2>{t("goal.artifactsTitle")}</h2>
                  <p>{t("goal.artifactsSub")}</p>
                </div>
              </div>
              {artifacts.length === 0 ? (
                <p className="goal-muted">{t("goal.noArtifacts")}</p>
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
                          {t("goal.artifactVersion")} <code>{a.version}</code>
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
                          {t("goal.resetAndResubmit")}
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
                            <Check size={14} /> {t("goal.approveArtifact")}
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
                            {t("goal.rejectArtifact")}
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
                  <h2>{t("goal.approvalsTitle")}</h2>
                  <p>{t("goal.approvalsSub")}</p>
                </div>
              </div>
              {approvals.filter((x) => x.status === "pending").length === 0 &&
              approvals.filter((x) => x.status === "approved").length === 0 ? (
                <p className="goal-muted">{t("goal.noApprovals")}</p>
              ) : (
                approvals
                  .filter(
                    (x) => x.status === "pending" || x.status === "approved",
                  )
                  .map((a) => (
                    <article className="review-card" key={a.id}>
                      <div className="goal-row">
                        <strong>{a.action}</strong>
                        <em className={`status-pill ${a.status}`}>
                          {a.status === "pending"
                            ? t("goal.state.pending")
                            : t("goal.state.approved")}
                        </em>
                      </div>
                      <p>{a.rationale}</p>
                      <pre>{JSON.stringify(a.arguments, null, 2)}</pre>
                      <small>
                        Run {a.source_run_id.slice(0, 8)} ·{" "}
                        {t("goal.approvalParams")}{" "}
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
                              <Check size={14} /> {t("goal.approve")}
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
                              {t("goal.reject")}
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
                            {t("goal.revoke")}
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
