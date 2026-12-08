import { useEffect, useState } from "react";
import { ShieldAlert, ShieldCheck } from "lucide-react";
import { api } from "../lib/api";
import { usePreferences } from "../lib/prefs";
import { nativeRequestError } from "./NativeChat";

// Tool execution is deny-by-default at two levels: the Agent must allow it and,
// inside a group, the group must allow it too. A group can never widen an Agent
// that refused. This is not a sandbox: Pi's bash tool has no command allowlist,
// so enabling it grants the service account's shell.
export function ToolPolicyCard({
  kind,
  id,
  name,
  onError,
}: {
  kind: "agent" | "group";
  id: string;
  name: string;
  onError?: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [allow, setAllow] = useState(false);
  const [revision, setRevision] = useState(0);
  const [loading, setLoading] = useState(true);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let active = true;
    setLoading(true);
    setError("");
    const read =
      kind === "agent"
        ? api
            .agentToolPolicy(id)
            .then((p) => ({ allow: p.agent_allow_tools, revision: p.revision }))
        : api
            .groupToolPolicy(id)
            .then((p) => ({
              allow: p.group_allow_tools,
              revision: p.revision,
            }));
    void read
      .then((value) => {
        if (!active) return;
        setAllow(value.allow);
        setRevision(value.revision);
      })
      .catch((e) => {
        if (active) setError(nativeRequestError(e, t));
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [kind, id, t]);

  const apply = async (next: boolean) => {
    setPending(true);
    setError("");
    try {
      const value =
        kind === "agent"
          ? await api.setAgentToolPolicy(id, next, revision)
          : await api.setGroupToolPolicy(id, next, revision);
      setAllow(
        "agent_allow_tools" in value
          ? value.agent_allow_tools
          : value.group_allow_tools,
      );
      setRevision(value.revision);
    } catch (e) {
      const message = nativeRequestError(e, t);
      setError(message);
      onError?.(message);
    } finally {
      setPending(false);
    }
  };

  return (
    <section
      className="tool-policy-card"
      aria-label={t("policy.cardAria", { name })}
    >
      <div className="tool-policy-heading">
        {allow ? <ShieldAlert size={15} /> : <ShieldCheck size={15} />}
        <strong>{t("policy.title")}</strong>
        <span className={allow ? "tool-policy-on" : "tool-policy-off"}>
          {loading
            ? t("policy.loading")
            : allow
              ? t("policy.allowed")
              : t("policy.denied")}
        </span>
      </div>
      <p className="field-hint">
        {kind === "agent" ? t("policy.agentHint") : t("policy.groupHint")}
      </p>
      <label className="tool-policy-toggle">
        <input
          type="checkbox"
          checked={allow}
          disabled={loading || pending}
          onChange={(e) => void apply(e.target.checked)}
        />
        <span>
          {kind === "agent" ? t("policy.allowAgent") : t("policy.allowGroup")}
        </span>
      </label>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}
