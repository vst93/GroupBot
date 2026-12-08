import { useEffect, useRef, useState } from "react";
import { CircleAlert, RefreshCw, ShieldCheck } from "lucide-react";
import { api, ApiError } from "../lib/api";
import type { NativeBinding, NativeProfile, NativeSession } from "../lib/types";

const cliErrors: Record<string, string> = {
  native_cli_path_unavailable:
    "Pi CLI 路径不可用。请输入服务账号可执行的 Pi CLI 绝对路径。",
  native_cwd_unavailable:
    "工作目录不可访问。请检查目录是否存在，以及服务账号是否有权限访问。",
  native_agent_dir_unavailable:
    "Pi 配置目录不可访问。请检查路径和服务账号权限。",
  native_cli_start_failed:
    "Pi CLI 在此工作目录下未能启动。请核对入口路径、工作目录和服务账号权限。",
  native_cli_startup_failed:
    "Pi 启动后未应答握手。可能是入口是需派生进程的转发脚本（Volta、nvm、Homebrew、包装脚本）而「严格单进程策略」仍开启，也可能是继承的扩展、包或 MCP 在加载时派生子进程。请关闭严格策略或取消继承扩展。",
  native_cli_check_timeout:
    "Pi 未在时限内应答启动检查。请核对入口和工作目录后再保存。",
  native_cli_version_invalid:
    "此入口未返回 Pi 版本。请检查路径是否指向 Pi CLI。",
  native_configuration_unavailable:
    "原生扩展或所选路径对服务账号不可用。请核对扩展与目录。",
};

export function nativeError(code?: string | null) {
  const explanations: Record<string, string> = {
    native_configuration_unavailable:
      "原生路径不可用。请检查服务账号可访问的 CLI、工作目录和 Profile 目录。",
    native_open_failed:
      "无法打开原生会话。请检查 Session 文件和引用，系统会保留原有历史。",
    native_extension_unavailable:
      "产品扩展未能加载。请检查 native_extension 与原生扩展兼容性。",
    native_supervision_unavailable:
      "无法确认进程监督。请检查服务主机的进程监督。Linux 使用用户级 systemd/cgroup v2，macOS 使用 sandbox-exec，Windows 使用 Job Object。",
    native_resource_unknown:
      "原生进程资源状态未知。已暂停新的原生执行，需要先核对进程及副作用。",
    native_unknown:
      "投递结果尚未确认。不要重复发送这条指令，请先核对原生会话。",
    native_model_failed:
      "原生模型请求失败。请在原生工具中检查登录、模型和服务状态。",
    native_deadline: "已达到本次运行时限。请查看会话状态，确认资源是否停止。",
    native_cancelled: "已请求停止。会话状态会继续反映结算与资源核对结果。",
    native_tool_approval_required:
      "当前手动聊天不允许工具执行；本次工具操作已拒绝。",
    native_persistence_failed:
      "投递状态保存失败。请检查服务存储，不要盲目重发。",
    native_reference_unconfirmed:
      "原生会话文件尚未确认，不能继续使用此上下文。",
    recovery_required:
      "服务重启时发现未完成的运行。状态未知，系统没有自动重跑。",
    cancel_requires_reconciliation:
      "停止请求已记录，正在等待资源核对；尚不能视为进程已停止。",
    native_platform_unsupported:
      "这台服务器仅支持基础 Web/API。运行原生 Pi 需要 Linux、macOS 或 Windows 上可用的进程监督。",
    native_chat_unavailable:
      "服务尚未接通原生执行端。请配置 native_extension 后重启服务。",
  };
  if (!code) return "";
  const [base, diagnostic] = code.split(":", 2);
  const explanation =
    cliErrors[base] ??
    explanations[base] ??
    `原生执行异常（${base}）。请检查服务与会话状态。`;
  return diagnostic ? `${explanation}（诊断阶段：${diagnostic}）` : explanation;
}

export function nativeRequestError(error: unknown) {
  if (error instanceof ApiError) {
    if (cliErrors[error.code]) return cliErrors[error.code];
    if (error.code === "native_cli_check_busy")
      return "Pi 正在运行、检查或等待资源核对。请待当前操作结束后再保存。";
    if (error.code === "conflict")
      return "配置或状态已变化，或存在排队/运行/未知工作。请刷新后核对；不要重复提交未知指令。";
  }
  return error instanceof Error
    ? error.message
    : "请求失败，请检查连接后重试。";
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
      !window.confirm("放弃尚未保存的 Profile 引用？")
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
          <h2 id="profiles-title">原生 Profile</h2>
          <p>引用已有配置，不复制模型或凭证</p>
        </div>
        <button
          className="icon-button"
          aria-label="刷新 Profile"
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
        <p className="settings-empty">
          尚无 Profile。创建 Agent 时可使用系统 Pi，也可在此登记自定义路径。
        </p>
      ) : (
        <ul className="native-profile-list">
          {profiles.map((p) => (
            <li key={p.id}>
              <div>
                <strong>{p.name}</strong>
                <span>
                  版本 {p.generation} · 每次 {p.max_run_seconds} 秒 ·{" "}
                  {p.inherit_extensions ? "继承扩展" : "仅 GroupBot 扩展"} ·{" "}
                  {p.deny_child_processes ? "严格单进程" : "允许子进程"}
                </span>
              </div>
              <code>{p.cwd}</code>
              <button
                className="text-button"
                type="button"
                onClick={async () => {
                  if (
                    !window.confirm(
                      "归档此 Profile？已绑定 Agent 的 Profile 会被拒绝。",
                    )
                  )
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
                归档 Profile
              </button>
              <details>
                <summary>查看引用</summary>
                <dl>
                  <dt>CLI</dt>
                  <dd>
                    <code>{p.binary_path}</code>
                  </dd>
                  <dt>原生配置目录</dt>
                  <dd>
                    <code>{p.agent_dir || "继承原生默认目录"}</code>
                  </dd>
                  <dt>扩展加载</dt>
                  <dd>
                    {p.inherit_extensions
                      ? "继承该配置的扩展、包和 MCP 服务"
                      : "仅加载 GroupBot 扩展"}
                  </dd>
                  <dt>进程策略</dt>
                  <dd>
                    {p.deny_child_processes
                      ? "严格单进程（macOS 沙箱禁止派生子进程）"
                      : "允许 Pi 派生子进程"}
                  </dd>
                  <dt>技能</dt>
                  <dd>
                    {p.skills_dirs?.length
                      ? p.skills_dirs.join("、")
                      : "继承该配置自动发现的技能"}
                  </dd>
                </dl>
              </details>
            </li>
          ))}
        </ul>
      )}
      <p className="native-boundary">
        可信本地模式，扩展拥有服务账号权限。{" "}
        {verifyCLI
          ? "保存时会在所填工作目录实际启动一次 Pi 并等待握手。登录需要另外验证。"
          : "当前执行端未接通，保存时只登记路径。"}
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
          登记 Profile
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
          <label htmlFor="profile-name">Profile 名称</label>
          <input
            id="profile-name"
            autoFocus
            required
            maxLength={80}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <label htmlFor="profile-binary">Pi CLI 绝对路径</label>
          <input
            id="profile-binary"
            required
            pattern="/.*"
            spellCheck={false}
            placeholder="/absolute/path/to/pi"
            value={binary}
            onChange={(e) => setBinary(e.target.value)}
          />
          <label htmlFor="profile-cwd">工作目录绝对路径</label>
          <input
            id="profile-cwd"
            required
            pattern="/.*"
            spellCheck={false}
            placeholder="/absolute/approved/workspace"
            value={cwd}
            onChange={(e) => setCwd(e.target.value)}
          />
          <label htmlFor="profile-agent-dir">原生配置目录（可选）</label>
          <input
            id="profile-agent-dir"
            pattern="/.*"
            spellCheck={false}
            aria-describedby="profile-dir-hint"
            value={agentDir}
            onChange={(e) => setAgentDir(e.target.value)}
          />
          <p id="profile-dir-hint" className="field-hint">
            这些是服务主机上的已有路径，不是浏览器文件。留空继承 Pi
            默认目录；不填写密钥。
          </p>
          <label className="native-confirm">
            <input
              type="checkbox"
              checked={inheritExtensions}
              aria-describedby="profile-extensions-hint"
              onChange={(e) => setInheritExtensions(e.target.checked)}
            />
            <span>继承该 Profile 的扩展、包和 MCP 服务</span>
          </label>
          <p id="profile-extensions-hint" className="field-hint">
            默认只加载 GroupBot
            扩展：技能、模型、登录和项目说明仍照常继承。勾选后 Pi
            会加载该配置里的扩展、包与
            MCP；加载时会派生子进程的扩展将导致启动失败。保存时会实际启动一次 Pi
            来验证，失败则不保存。
          </p>
          <label className="native-confirm">
            <input
              type="checkbox"
              checked={denyChildProcesses}
              aria-describedby="profile-process-hint"
              onChange={(e) => setDenyChildProcesses(e.target.checked)}
            />
            <span>严格单进程策略（macOS 生效）</span>
          </label>
          <p id="profile-process-hint" className="field-hint">
            仅在 macOS 生效，用系统沙箱拒绝 Pi
            派生子进程，收紧运行边界。默认关闭：转发脚本入口（Volta、nvm、Homebrew、自建
            wrapper）解析自身路径时就要派生子进程，开启后 Pi
            往往无法启动。只有入口是真正的可执行文件且不需要子进程时才建议开启。
          </p>
          <label htmlFor="profile-skills">技能目录（每行一个绝对路径，可选）</label>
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
            以 `--skill` 传给 Pi。技能只在模型判断需要时才读取正文，不会每轮注入。留空则沿用该配置自动发现的技能。
          </p>
          <label htmlFor="profile-seconds">每次运行时限（秒）</label>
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
            <span>
              我信任该 Profile
              的配置和扩展，理解它继承本地账号权限，不是隔离环境。
            </span>
          </label>
          <div className="native-form-actions">
            <button
              className="secondary-button"
              type="button"
              disabled={pending}
              onClick={close}
            >
              取消登记
            </button>
            <button className="primary-button" disabled={pending} type="submit">
              {pending
                ? verifyCLI
                  ? "正在检查 Pi CLI…"
                  : "保存中…"
                : "保存 Profile"}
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
      <summary>执行 Profile</summary>
      {binding ? (
        <p>
          绑定代次 {binding.generation} · Profile 版本{" "}
          {binding.profile_generation}
          <br />
          {profiles.find((p) => p.id === binding.profile_id)?.name ??
            binding.profile_id}
        </p>
      ) : (
        <p>正在读取绑定…</p>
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
          更换为
          <select
            value={selected}
            onChange={(e) => {
              setSelected(e.target.value);
              setConfirmed(false);
            }}
            required
          >
            <option value="">选择另一 Profile 或新版本</option>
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
          <span>
            我确认启用新上下文。旧聊天和引用保留，但历史不会重放给新 Profile。
          </span>
        </label>
        <button
          type="submit"
          className="secondary-button"
          disabled={busy || !binding || !target || same || !confirmed}
        >
          {busy ? "切换中…" : "更换 Profile"}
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

const states: Record<NativeSession["state"], [string, string]> = {
  new: ["尚未启动", "目前只有会话引用。首次原生回复后才确认文件持久化。"],
  ready: ["可继续对话", "下次输入沿用同一原生会话；模型和历史由 Pi 管理。"],
  busy: ["执行或资源核对中", "新输入在服务端排队；停止请求不等于资源已释放。"],
  degraded: [
    "会话不可继续",
    "引用或投递结果未确认。请先核对文件与运行，系统不会重建历史或盲目重发。",
  ],
  quarantined: [
    "资源状态未知",
    "已暂停新的原生执行。需要核对进程和副作用，不能通过新建会话绕过。",
  ],
  retired: ["旧上下文已停用", "该引用仅保留，不会继续投递或重放旧历史。"],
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
}: {
  sessions: NativeSession[];
  loading: boolean;
  error: string;
  ready: boolean;
  unavailableReason?: string;
  globallyBlocked?: boolean;
}) {
  const current = [...sessions].reverse().find((s) => s.state !== "retired");
  const cliFailed =
    current?.state === "degraded" &&
    Boolean(
      current.error_code && cliErrors[current.error_code.split(":", 1)[0]],
    );
  const title = error
    ? "状态待确认"
    : globallyBlocked
      ? "原生执行已暂停"
      : !ready
        ? "执行端未接通"
        : loading && !current
          ? "正在读取状态…"
          : current
            ? cliFailed
              ? "Pi CLI 检查失败"
              : states[current.state][0]
            : sessions.some((s) => s.state === "retired")
              ? "新上下文待启动"
              : "等待会话引用";
  const reason = error
    ? `${error}。无法确认状态时暂停发送，请刷新。`
    : globallyBlocked
      ? "有会话的资源状态未知。新会话也不能绕过，需先核对进程与副作用。"
      : !ready
        ? nativeError(unavailableReason || "native_chat_unavailable")
        : current?.error_code
          ? nativeError(current.error_code)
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
  const { current, cliFailed } = nativeSessionSummary({
    sessions,
    loading,
    error,
    ready,
    unavailableReason,
    globallyBlocked,
  });
  const blocked =
    current?.state === "degraded" || current?.state === "quarantined";
  return (
    <section
      className={`native-session-status ${blocked || error || !ready || globallyBlocked ? "native-session-warning" : ""}`}
      aria-label="原生会话状态"
      tabIndex={0}
    >
      <div className="native-session-heading">
        <ShieldCheck size={16} />
        <strong>
          Pi 原生 ·{" "}
          {error
            ? "状态待确认"
            : globallyBlocked
              ? "原生执行已暂停"
              : !ready
                ? "执行端未接通"
                : loading && !current
                  ? "正在读取状态…"
                  : current
                    ? cliFailed
                      ? "Pi CLI 检查失败"
                      : states[current.state][0]
                    : sessions.some((s) => s.state === "retired")
                      ? "新上下文待启动"
                      : "等待会话引用"}
        </strong>
        <button
          className="icon-button"
          aria-label="刷新原生状态"
          onClick={onRefresh}
          disabled={loading}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {globallyBlocked && (
        <p role="status">
          原生执行已暂停：有会话的资源状态未知。当前新会话也不能绕过，需先核对进程与副作用。
        </p>
      )}
      {!ready && (
        <p role="status">
          {nativeError(unavailableReason || "native_chat_unavailable")}
        </p>
      )}
      {error ? (
        <p role="alert">
          <CircleAlert size={14} /> {error}。无法确认状态时暂停发送，请刷新。
        </p>
      ) : (
        current && !cliFailed && <p role="status">{states[current.state][1]}</p>
      )}
      {!current && !loading && sessions.some((s) => s.state === "retired") && (
        <p>
          Profile
          已显式更换。首次输入将创建新上下文，旧记录保留但不会重放；这不是恢复旧历史。
        </p>
      )}
      {current?.error_code &&
        current.error_code !== "execution_unreconciled" && (
          <p className="native-error">{nativeError(current.error_code)}</p>
        )}
      <details>
        <summary>Profile 与能力边界</summary>
        <p>
          可信本地手动私聊，不是沙箱。GroupBot 记忆、目录与协作工具始终可用；其他原生工具默认被拒绝，需在 Agent 配置中显式开启，被拒的工具不会中断回复。发送会调用原生模型，Token
          与费用未知。
        </p>
        {current && (
          <dl>
            <dt>Profile</dt>
            <dd>
              {profiles.find((p) => p.id === current.profile_id)?.name ??
                current.profile_id}{" "}
              · v{current.profile_generation}
            </dd>
            <dt>绑定代次</dt>
            <dd>{current.generation}</dd>
            <dt>原生 ID</dt>
            <dd>
              <code>{current.native_id || "尚未分配"}</code>
            </dd>
            <dt>文件引用</dt>
            <dd>
              <code>{current.reference}</code>
            </dd>
          </dl>
        )}
      </details>
    </section>
  );
}
