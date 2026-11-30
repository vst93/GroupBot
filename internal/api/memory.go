package api

import (
	"net/http"
	"strconv"
	"strings"

	"groupbot/internal/storage"
)

func memoryScope(r *http.Request) (string, string, string, string) {
	q := r.URL.Query()
	return q.Get("scope_type"), q.Get("agent_id"), q.Get("group_id"), q.Get("session_id")
}
func (a *API) memories(w http.ResponseWriter, r *http.Request) {
	after, limit, ok := page(w, r)
	if !ok {
		return
	}
	scope, agent, group, session := memoryScope(r)
	items, err := a.service.Store.Memories(r.Context(), owner, scope, agent, group, session, after, limit)
	if err != nil {
		failure(w, err)
		return
	}
	next := after
	if len(items) > 0 {
		next = items[len(items)-1].Cursor
	}
	write(w, 200, map[string]any{"items": items, "next_cursor": next})
}
func (a *API) createMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ScopeType    string   `json:"scope_type"`
		AgentID      string   `json:"agent_id"`
		GroupID      string   `json:"group_id"`
		SessionID    string   `json:"session_id"`
		Kind         string   `json:"kind"`
		Content      string   `json:"content"`
		SourceRefs   []string `json:"source_refs"`
		Status       string   `json:"status"`
		Sensitivity  string   `json:"sensitivity"`
		SupersedesID string   `json:"supersedes_id"`
		Tags         []string `json:"tags"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Status == "" {
		body.Status = "candidate"
	}
	if body.Sensitivity == "" {
		body.Sensitivity = "normal"
	}
	item, err := a.service.Store.CreateMemory(r.Context(), owner, storage.MemorySpec{ScopeType: body.ScopeType, AgentID: body.AgentID, GroupID: body.GroupID, SessionID: body.SessionID, Kind: body.Kind, Content: body.Content, SourceRefs: body.SourceRefs, Status: body.Status, Sensitivity: body.Sensitivity, SupersedesID: body.SupersedesID, Tags: body.Tags})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 201, item)
}
func (a *API) memory(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Memory(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, item)
}
func (a *API) updateMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision int64     `json:"expected_revision"`
		Content          *string   `json:"content"`
		Status           *string   `json:"status"`
		Sensitivity      *string   `json:"sensitivity"`
		SourceRefs       *[]string `json:"source_refs"`
		Tags             *[]string `json:"tags"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.ExpectedRevision < 1 || body.Content == nil && body.Status == nil && body.Sensitivity == nil && body.SourceRefs == nil && body.Tags == nil {
		problem(w, 400, "invalid_memory_update", "Provide expected_revision and at least one change")
		return
	}
	item, err := a.service.Store.UpdateMemory(r.Context(), owner, r.PathValue("id"), storage.MemoryPatch{ExpectedRevision: body.ExpectedRevision, Content: body.Content, Status: body.Status, Sensitivity: body.Sensitivity, SourceRefs: body.SourceRefs, Tags: body.Tags})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, item)
}
func (a *API) deleteMemory(w http.ResponseWriter, r *http.Request) {
	value := strings.Trim(r.Header.Get("If-Match"), "\"")
	revision, err := strconv.ParseInt(value, 10, 64)
	if err != nil || revision < 1 {
		problem(w, 400, "invalid_revision", "If-Match must contain the current numeric revision")
		return
	}
	if err = a.service.Store.DeleteMemory(r.Context(), owner, r.PathValue("id"), revision); err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	w.WriteHeader(204)
}
func (a *API) exportMemories(w http.ResponseWriter, r *http.Request) {
	scope, agent, group, session := memoryScope(r)
	body, err := a.service.Store.ExportMemories(r.Context(), owner, scope, agent, group, session)
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="groupbot-memories.md"`)
	w.WriteHeader(200)
	_, _ = w.Write([]byte(body))
}
func (a *API) memoryAudit(w http.ResponseWriter, r *http.Request) {
	after, limit, ok := page(w, r)
	if !ok {
		return
	}
	items, err := a.service.Store.MemoryAudit(r.Context(), owner, r.PathValue("id"), after, limit)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}
