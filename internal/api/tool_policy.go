package api

import (
	"net/http"
)

// Native tool execution is a two-level, deny-by-default decision: the Agent must
// allow it, and inside a group the group must allow it too. A lower level can
// never widen the higher one, which is why the effective value is a conjunction.
// Neither level is a sandbox: Pi's bash tool has no command allowlist.
func (a *API) agentToolPolicy(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	id := r.PathValue("id")
	agentRevision, _, err := a.service.Store.ToolPolicyRevisions(r.Context(), owner, id, "")
	if err != nil {
		failure(w, err)
		return
	}
	policy, err := a.service.Store.NativeToolPolicyFor(r.Context(), owner, id, "")
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{
		"agent_allow_tools": policy.AgentAllow,
		"revision":          agentRevision,
		"is_sandbox":        false,
	})
}

func (a *API) setAgentToolPolicy(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	var body struct {
		AllowTools bool `json:"allow_tools"`
		Revision   int  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Revision < 0 {
		problem(w, 400, "invalid_revision", "A tool policy change requires its current revision")
		return
	}
	policy, err := a.service.Store.SetAgentToolPolicy(r.Context(), owner, r.PathValue("id"), body.AllowTools, body.Revision)
	if err != nil {
		failure(w, err)
		return
	}
	agentRevision, _, err := a.service.Store.ToolPolicyRevisions(r.Context(), owner, r.PathValue("id"), "")
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, map[string]any{
		"agent_allow_tools": policy.AgentAllow,
		"revision":          agentRevision,
		"is_sandbox":        false,
	})
}

func (a *API) groupToolPolicy(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	id := r.PathValue("id")
	if _, err := a.service.Store.Group(r.Context(), owner, id); err != nil {
		failure(w, err)
		return
	}
	_, groupRevision, err := a.service.Store.ToolPolicyRevisions(r.Context(), owner, "", id)
	if err != nil {
		failure(w, err)
		return
	}
	policy, err := a.service.Store.GroupToolPolicy(r.Context(), owner, id)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{
		"group_allow_tools": policy,
		"revision":          groupRevision,
		"is_sandbox":        false,
	})
}

func (a *API) setGroupToolPolicy(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	var body struct {
		AllowTools bool `json:"allow_tools"`
		Revision   int  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Revision < 0 {
		problem(w, 400, "invalid_revision", "A tool policy change requires its current revision")
		return
	}
	id := r.PathValue("id")
	if _, err := a.service.Store.SetGroupToolPolicy(r.Context(), owner, id, body.AllowTools, body.Revision); err != nil {
		failure(w, err)
		return
	}
	policy, err := a.service.Store.GroupToolPolicy(r.Context(), owner, id)
	if err != nil {
		failure(w, err)
		return
	}
	_, groupRevision, err := a.service.Store.ToolPolicyRevisions(r.Context(), owner, "", id)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, map[string]any{
		"group_allow_tools": policy,
		"revision":          groupRevision,
		"is_sandbox":        false,
	})
}
