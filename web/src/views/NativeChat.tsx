import { useEffect, useRef, useState } from "react";
import { CircleAlert, RefreshCw, ShieldCheck } from "lucide-react";
import { api, ApiError } from "../lib/api";
import { translate, usePreferences } from "../lib/prefs";
import type { NativeBinding, NativeProfile, NativeSession } from "../lib/types";

// Codes come from the API; the copy lives in the dictionary so an English UI
// explains a native failure in English. A code without an entry still gets a
// readable fallback that names it, never a blank message.
const cliErrorKeys: Record<string, string> = {
  native_cli_path_unavailable: "native.cli.pathUnavailable",
  native_cwd_unavailable: "native.cli.cwdUnavailable",
  native_agent_dir_unavailable: "native.cli.agentDirUnavailable",
  native_cli_start_failed: "native.cli.startFailed",
  native_cli_startup_failed: "native.cli.startupFailed",
  native_cli_check_timeout: "native.cli.checkTimeout",
  native_cli_version_invalid: "native.cli.versionInvalid",
  native_configuration_unavailable: "native.cli.configurationUnavailable",
};

const explanationKeys: Record<string, string> = {
  native_configuration_unavailable: "native.explain.configurationUnavailable",
  native_open_failed: "native.explain.openFailed",
  native_extension_unavailable: "native.explain.extensionUnavailable",
  native_supervision_unavailable: "native.explain.supervisionUnavailable",
  native_resource_unknown: "native.explain.resourceUnknown",
  native_unknown: "native.explain.unknown",
  native_model_failed: "native.explain.modelFailed",
  native_deadline: "native.explain.deadline",
  native_cancelled: "native.explain.cancelled",
  native_tool_approval_required: "native.explain.toolApprovalRequired",
  native_persistence_failed: "native.explain.persistenceFailed",
  native_reference_unconfirmed: "native.explain.referenceUnconfirmed",
  recovery_required: "native.explain.recoveryRequired",
  cancel_requires_reconciliation: "native.explain.cancelRequiresReconciliation",
  native_platform_unsupported: "native.explain.platformUnsupported",
  native_chat_unavailable: "native.explain.chatUnavailable",
};

export function nativeError(
  code?: string | null,
  t: (key: string, params?: Record<string, string | number>) => string = (
    key,
    params,
  ) => translate("zh", key, params),
) {
  if (!code) return "";
  const [base, diagnostic] = code.split(":", 2);
  const key = cliErrorKeys[base] ?? explanationKeys[base];
  const explanation = key
    ? t(key)
    : t("native.explain.fallback", { code: base });
  return diagnostic
    ? `${explanation}${t("native.explain.diagnostic", { stage: diagnostic })}`
    : explanation;
}

export function nativeRequestError(
  error: unknown,
  t: (key: string, params?: Record<string, string | number>) => string = (
    key,
    params,
  ) => translate("zh", key, params),
) {
  if (error instanceof ApiError) {
    const key = cliErrorKeys[error.code];
    if (key) return t(key);
    if (error.code === "native_cli_check_busy")
      return t("native.err.checkBusy");
    if (error.code === "conflict") return t("native.err.conflict");
  }
  return error instanceof Error ? error.message : t("native.err.requestFailed");
}

export function ProfileManager({
  profiles,
  onSaved,
  onRefresh,
  verifyCLI = false,
}: {
  profiles: NativeProfile[];
  verifyCLI?: boolean;
  onSaved: (profile: NativeProfile) => void;
  onRefresh: () => Promise<void>;
}) {
  const { t } = usePreferences();
  const [editing, setEditing] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [binary, setBinary] = useState("");
  const [cwd, setCwd] = useState("");
  const [agentDir, setAgentDir] = useState("");
  const [seconds, setSeconds] = useState(120);
  const [inheritExtensions, setInheritExtensions] = useState(false);
  // Default off: the strict policy also blocks launcher shims, which is the
  // most common reason Pi never answers the handshake on macOS.
  const [denyChildProcesses, setDenyChildProcesses] = useState(false);
  // Newline-separated absolute paths, passed to Pi as repeated --skill flags.
  const [skills, setSkills] = useState("");
  const [trusted, setTrusted] = useState(false);
  const errorRef = useRef<HTMLParagraphElement>(null);
  const addRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (error) errorRef.current?.focus();
  }, [error]);
  const close = () => {
    if (pending) return;
    if (
      (name || binary || cwd || agentDir) &&
      !window.confirm(t("native.profile.discardConfirm"))
    )
      return;
    setEditing(false);
    addRef.current?.focus();
  };
  return (
    <section
      className="settings-card native-profiles"
      aria-labelledby="profiles-title"
    >
      <div className="settings-card-head">
        <div className="context-icon blue">
          <ShieldCheck size={16} />
        </div>
        <div>
          <h2 id="profiles-title">{t("native.profile.title")}</h2>
          <p>{t("native.profile.subtitle")}</p>
        </div>
        <button
          className="icon-button"
          aria-label={t("native.profile.refresh")}
          disabled={pending}
          onClick={() => {
            setError("");
            void onRefresh().catch((e) => setError(nativeRequestError(e)));
          }}
        >
          <RefreshCw size={16} />
        </button>
      </div>
      {profiles.length === 0 ? (
        <p className="settings-empty">{t("native.profile.empty")}</p>
      ) : (
        <ul className="native-profile-list">
          {profiles.map((p) => (
            <li key={p.id}>
              <div>
                <strong>{p.name}</strong>
                <span>
                  {t("native.profile.versionLine", {
                    generation: p.generation,
                    seconds: p.max_run_seconds,
                    extensions: p.inherit_extensions
                      ? t("native.profile.inheritExtensions")
                      : t("native.profile.onlyGroupBot"),
                    process: p.deny_child_processes
                      ? t("native.profile.strictProcess")
                      : t("native.profile.allowChild"),
                  })}
                </span>
              </div>
              <code>{p.cwd}</code>
              <button
                className="text-button"
                type="button"
                onClick={async () => {
                  if (!window.confirm(t("native.profile.archiveConfirm")))
                    return;
                  setPending(true);
                  setError("");
                  try {
                    await api.archiveProfile(p.id);
                    await onRefresh();
                  } catch (e) {
                    setError(nativeRequestError(e));
                  } finally {
                    setPending(false);
                  }
                }}
                disabled={pending}
              >
                {t("native.profile.archive")}
              </button>
              <details>
                <summary>{t("native.profile.details")}</summary>
                <dl>
                  <dt>{t("native.profile.dtCli")}</dt>
                  <dd>
                    <code>{p.binary_path}</code>
                  </dd>
                  <dt>{t("native.profile.dtAgentDir")}</dt>
                  <dd>
                    <code>
                      {p.agent_dir || t("native.profile.inheritDefaultDir")}
                    </code>
                  </dd>
                  <dt>{t("native.profile.dtExtensions")}</dt>
                  <dd>
                    {p.inherit_extensions
                      ? t("native.profile.inheritExtensionsDetail")
                      : t("native.profile.onlyGroupBotDetail")}
                  </dd>
                  <dt>{t("native.profile.dtProcess")}</dt>
                  <dd>
                    {p.deny_child_processes
                      ? t("native.profile.strictProcessDetail")
                      : t("native.profile.allowChildDetail")}
                  </dd>
                  <dt>{t("native.profile.dtSkills")}</dt>
                  <dd>
                    {p.skills_dirs?.length
                      ? p.skills_dirs.join(t("native.profile.listSeparator"))
                      : t("native.profile.inheritSkills")}
                  </dd>
                </dl>
              </details>
            </li>
          ))}
        </ul>
      )}
      <p className="native-boundary">
        {t("native.profile.boundaryTrusted")}{" "}
        {verifyCLI
          ? t("native.profile.boundaryVerify")
          : t("native.profile.boundaryNoVerify")}
      </p>
      {!editing ? (
        <button
          ref={addRef}
          className="secondary-button"
          onClick={() => {
            setEditing(true);
            setError("");
          }}
        >
          {t("native.profile.register")}
        </button>
      ) : (
        <form
          className="native-profile-form"
          onSubmit={async (event) => {
            event.preventDefault();
            setPending(true);
            setError("");
            try {
              const p = await api.createProfile({
                name: name.trim(),
                binary_path: binary.trim(),
                cwd: cwd.trim(),
                agent_dir: agentDir.trim(),
                trust_mode: "personal_trusted_local",
                trust_acknowledged: trusted,
                max_run_seconds: seconds,
                inherit_extensions: inheritExtensions,
                deny_child_processes: denyChildProcesses,
                skills_dirs: skills
                  .split("\n")
                  .map((line) => line.trim())
                  .filter(Boolean),
              });
              onSaved(p);
              setName("");
              setBinary("");
              setCwd("");
              setAgentDir("");
              setInheritExtensions(false);
              setDenyChildProcesses(false);
              setSkills("");
              setTrusted(false);
              setEditing(false);
              window.setTimeout(() => addRef.current?.focus(), 0);
            } catch (e) {
              setError(nativeRequestError(e));
            } finally {
              setPending(false);
            }
          }}
        >
          <label htmlFor="profile-name">{t("native.profile.nameLabel")}</label>
          <input
            id="profile-name"
            autoFocus
            required
            maxLength={80}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <label htmlFor="profile-binary">
            {t("native.profile.binaryLabel")}
          </label>
          <input
            id="profile-binary"
            required
            pattern="/.*"
            spellCheck={false}
            placeholder="/absolute/path/to/pi"
            value={binary}
            onChange={(e) => setBinary(e.target.value)}
          />
          <label htmlFor="profile-cwd">{t("native.profile.cwdLabel")}</label>
          <input
            id="profile-cwd"
            required
            pattern="/.*"
            spellCheck={false}
            placeholder="/absolute/approved/workspace"
            value={cwd}
            onChange={(e) => setCwd(e.target.value)}
          />
          <label htmlFor="profile-agent-dir">
            {t("native.profile.agentDirLabel")}
          </label>
          <input
            id="profile-agent-dir"
            pattern="/.*"
            spellCheck={false}
            aria-describedby="profile-dir-hint"
            value={agentDir}
            onChange={(e) => setAgentDir(e.target.value)}
          />
          <p id="profile-dir-hint" className="field-hint">
            {t("native.profile.dirHint")}
          </p>
          <label className="native-confirm">
            <input
              type="checkbox"
              checked={inheritExtensions}
              aria-describedby="profile-extensions-hint"
              onChange={(e) => setInheritExtensions(e.target.checked)}
            />
            <span>{t("native.profile.inheritLabel")}</span>
          </label>
          <p id="profile-extensions-hint" className="field-hint">
            {t("native.profile.inheritHint")}
          </p>
          <label className="native-confirm">
            <input
              type="checkbox"
              checked={denyChildProcesses}
              aria-describedby="profile-process-hint"
              onChange={(e) => setDenyChildProcesses(e.target.checked)}
            />
            <span>{t("native.profile.strictLabel")}</span>
          </label>
          <p id="profile-process-hint" className="field-hint">
            {t("native.profile.strictHint")}
          </p>
          <label htmlFor="profile-skills">
            {t("native.profile.skillsLabel")}
          </label>
          <textarea
            id="profile-skills"
            rows={2}
            spellCheck={false}
            aria-describedby="profile-skills-hint"
            value={skills}
            onChange={(event) => setSkills(event.target.value)}
            placeholder="/home/you/skills/pdf-tools"
          />
          <p id="profile-skills-hint" className="field-hint">
            {t("native.profile.skillsHint")}
          </p>
          <label htmlFor="profile-seconds">
            {t("native.profile.secondsLabel")}
          </label>
          <input
            id="profile-seconds"
            type="number"
            min={5}
            max={3600}
            required
            value={seconds}
            onChange={(e) => setSeconds(Number(e.target.value))}
          />
          <label className="native-confirm">
            <input
              type="checkbox"
              required
              checked={trusted}
              onChange={(e) => setTrusted(e.target.checked)}
            />
            <span>{t("native.profile.trustLabel")}</span>
          </label>
          <div className="native-form-actions">
            <button
              className="secondary-button"
              type="button"
              disabled={pending}
              onClick={close}
            >
              {t("native.profile.cancel")}
            </button>
            <button className="primary-button" disabled={pending} type="submit">
              {pending
                ? verifyCLI
                  ? t("native.profile.checking")
                  : t("native.profile.saving")
                : t("native.profile.save")}
            </button>
          </div>
        </form>
      )}
      {error && (
        <p ref={errorRef} tabIndex={-1} className="field-error" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}

export function NativeProfileBinding({
  agentId,
  profiles,
  onChanged,
}: {
  agentId: string;
  profiles: NativeProfile[];
  onChanged: () => void;
}) {
  const { t } = usePreferences();
  const [binding, setBinding] = useState<NativeBinding>();
  const [selected, setSelected] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    let current = true;
    setError("");
    void api
      .nativeBinding(agentId)
      .then((b) => {
        if (current) setBinding(b);
      })
      .catch((e) => {
        if (current) setError(nativeRequestError(e));
      });
    return () => {
      current = false;
    };
  }, [agentId, open]);
  const target = profiles.find((p) => p.id === selected);
  const same =
    target?.id === binding?.profile_id &&
    target?.generation === binding?.profile_generation;
  return (
    <details
      className="native-binding"
      open={open}
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>{t("native.binding.summary")}</summary>
      {binding ? (
        <p>
          {t("native.binding.generationLine", {
            generation: binding.generation,
            profileGeneration: binding.profile_generation,
          })}
          <br />
          {profiles.find((p) => p.id === binding.profile_id)?.name ??
            binding.profile_id}
        </p>
      ) : (
        <p>{t("native.binding.loading")}</p>
      )}
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          if (!target || !binding || !confirmed || same) return;
          setBusy(true);
          setError("");
          try {
            setBinding(
              await api.rebindNative(agentId, {
                profile_id: target.id,
                profile_generation: target.generation,
                expected_generation: binding.generation,
                new_context_acknowledged: true,
              }),
            );
            setConfirmed(false);
            setSelected("");
            onChanged();
          } catch (e) {
            setError(nativeRequestError(e));
          } finally {
            setBusy(false);
          }
        }}
      >
        <label>
          {t("native.binding.changeTo")}
          <select
            value={selected}
            onChange={(e) => {
              setSelected(e.target.value);
              setConfirmed(false);
            }}
            required
          >
            <option value="">{t("native.binding.choose")}</option>
            {profiles.map((p) => (
              <option value={p.id} key={p.id}>
                {p.name} · v{p.generation}
              </option>
            ))}
          </select>
        </label>
        <label className="native-confirm">
          <input
            type="checkbox"
            required
            checked={confirmed}
            onChange={(e) => setConfirmed(e.target.checked)}
          />
          <span>{t("native.binding.confirmLabel")}</span>
        </label>
        <button
          type="submit"
          className="secondary-button"
          disabled={busy || !binding || !target || same || !confirmed}
        >
          {busy ? t("native.binding.switching") : t("native.binding.rebind")}
        </button>
        {error && (
          <p className="field-error" role="alert">
            {error}
          </p>
        )}
      </form>
    </details>
  );
}

// Session states are a closed set, so the copy is a key pair rather than a
// lookup that silently falls back to Chinese.
const stateKeys: Record<NativeSession["state"], [string, string]> = {
  new: ["native.state.new.title", "native.state.new.detail"],
  ready: ["native.state.ready.title", "native.state.ready.detail"],
  busy: ["native.state.busy.title", "native.state.busy.detail"],
  degraded: ["native.state.degraded.title", "native.state.degraded.detail"],
  quarantined: [
    "native.state.quarantined.title",
    "native.state.quarantined.detail",
  ],
  retired: ["native.state.retired.title", "native.state.retired.detail"],
};

// nativeSessionSummary derives the one-line status the chat column needs. The
// full record stays in the detail panel, so a blocked session is still explained
// where the operator is typing instead of only behind a tab.
export function nativeSessionSummary({
  sessions,
  loading,
  error,
  ready,
  unavailableReason,
  globallyBlocked = false,
  t,
}: {
  sessions: NativeSession[];
  loading: boolean;
  error: string;
  ready: boolean;
  unavailableReason?: string;
  globallyBlocked?: boolean;
  t: (key: string, params?: Record<string, string | number>) => string;
}) {
  const current = [...sessions].reverse().find((s) => s.state !== "retired");
  const cliFailed =
    current?.state === "degraded" &&
    Boolean(
      current.error_code && cliErrorKeys[current.error_code.split(":", 1)[0]],
    );
  const title = error
    ? t("native.summary.pendingState")
    : globallyBlocked
      ? t("native.summary.globallyBlocked")
      : !ready
        ? t("native.summary.notReady")
        : loading && !current
          ? t("native.summary.loading")
          : current
            ? cliFailed
              ? t("native.summary.cliFailed")
              : t(stateKeys[current.state][0])
            : sessions.some((s) => s.state === "retired")
              ? t("native.summary.newContext")
              : t("native.summary.awaiting");
  const reason = error
    ? t("native.summary.errorReason", { error })
    : globallyBlocked
      ? t("native.summary.blockedReason")
      : !ready
        ? nativeError(unavailableReason || "native_chat_unavailable", t)
        : current?.error_code
          ? nativeError(current.error_code, t)
          : "";
  // Only a blocking condition earns space above the conversation.
  const blocking = Boolean(
    error ||
    globallyBlocked ||
    !ready ||
    current?.state === "degraded" ||
    current?.state === "quarantined",
  );
  return { current, cliFailed, title, reason, blocking };
}

export function NativeSessionStatus({
  sessions,
  loading,
  error,
  ready,
  unavailableReason,
  globallyBlocked = false,
  profiles,
  onRefresh,
}: {
  sessions: NativeSession[];
  loading: boolean;
  error: string;
  ready: boolean;
  unavailableReason?: string;
  globallyBlocked?: boolean;
  profiles: NativeProfile[];
  onRefresh: () => void;
}) {
  const { t } = usePreferences();
  const { current, cliFailed, title } = nativeSessionSummary({
    sessions,
    loading,
    error,
    ready,
    unavailableReason,
    globallyBlocked,
    t,
  });
  const blocked =
    current?.state === "degraded" || current?.state === "quarantined";
  return (
    <section
      className={`native-session-status ${blocked || error || !ready || globallyBlocked ? "native-session-warning" : ""}`}
      aria-label={t("native.status.aria")}
      tabIndex={0}
    >
      <div className="native-session-heading">
        <ShieldCheck size={16} />
        <strong>{t("native.status.heading", { state: title })}</strong>
        <button
          className="icon-button"
          aria-label={t("native.status.refresh")}
          onClick={onRefresh}
          disabled={loading}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {globallyBlocked && <p role="status">{t("native.status.blocked")}</p>}
      {!ready && (
        <p role="status">
          {nativeError(unavailableReason || "native_chat_unavailable", t)}
        </p>
      )}
      {error ? (
        <p role="alert">
          <CircleAlert size={14} /> {t("native.summary.errorReason", { error })}
        </p>
      ) : (
        current &&
        !cliFailed && <p role="status">{t(stateKeys[current.state][1])}</p>
      )}
      {!current && !loading && sessions.some((s) => s.state === "retired") && (
        <p>{t("native.status.replaced")}</p>
      )}
      {current?.error_code &&
        current.error_code !== "execution_unreconciled" && (
          <p className="native-error">{nativeError(current.error_code, t)}</p>
        )}
      <details>
        <summary>{t("native.status.details")}</summary>
        <p>{t("native.status.boundary")}</p>
        {current && (
          <dl>
            <dt>{t("native.status.dtProfile")}</dt>
            <dd>
              {profiles.find((p) => p.id === current.profile_id)?.name ??
                current.profile_id}{" "}
              · v{current.profile_generation}
            </dd>
            <dt>{t("native.status.dtGeneration")}</dt>
            <dd>{current.generation}</dd>
            <dt>{t("native.status.dtNativeId")}</dt>
            <dd>
              <code>{current.native_id || t("native.status.unassigned")}</code>
            </dd>
            <dt>{t("native.status.dtReference")}</dt>
            <dd>
              <code>{current.reference}</code>
            </dd>
          </dl>
        )}
      </details>
    </section>
  );
}
