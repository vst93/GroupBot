package api

import (
	"encoding/json"
	"errors"
	"groupbot/internal/storage"
	"net/http"
	"strconv"
	"strings"
)

func (a *API) nativeCollaborationAudit(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	after := int64(0)
	var err error
	if raw := r.URL.Query().Get("after"); raw != "" {
		after, err = strconv.ParseInt(raw, 10, 64)
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
	}
	if err != nil || after < 0 || limit < 1 || limit > 199 {
		problem(w, 400, "invalid_audit_cursor", "after must be nonnegative and limit must be 1..199")
		return
	}
	items, hasMore, err := a.service.Store.NativeCollaborationAudits(r.Context(), owner, r.PathValue("id"), after, limit)
	if err != nil {
		failure(w, err)
		return
	}
	next := after
	if len(items) > 0 {
		next = items[len(items)-1].Cursor
	}
	write(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next, "has_more": hasMore})
}

func (a *API) nativeMemory(w http.ResponseWriter, r *http.Request) {
	if !a.options.NativeDevelopment {
		problem(w, 409, "native_development_required", "Native memory tools are unavailable")
		return
	}
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		problem(w, 401, "unauthorized", "A run-scoped credential is required")
		return
	}
	capability, ok := a.service.ValidateNativeCapability(strings.TrimPrefix(header, "Bearer "))
	if !ok {
		problem(w, 401, "unauthorized", "The run-scoped credential is invalid or expired")
		return
	}
	var body struct {
		OperationID string          `json:"operation_id"`
		Operation   string          `json:"operation"`
		Arguments   json.RawMessage `json:"arguments"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.Arguments) == 0 {
		body.Arguments = json.RawMessage(`{}`)
	}
	result, err := a.service.Store.NativeMemoryQuery(r.Context(), capability.RunID, capability.SessionID, capability.AgentID, capability.Fence, body.Operation, body.OperationID, body.Arguments)
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(result, '\n'))
}

func (a *API) nativeCollaboration(w http.ResponseWriter, r *http.Request) {
	if !a.options.NativeDevelopment {
		problem(w, 409, "native_development_required", "Native collaboration is unavailable")
		return
	}
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		problem(w, 401, "unauthorized", "A run-scoped credential is required")
		return
	}
	capability, ok := a.service.ValidateNativeCapability(strings.TrimPrefix(header, "Bearer "))
	if !ok {
		problem(w, 401, "unauthorized", "The run-scoped credential is invalid or expired")
		return
	}
	var body struct {
		OperationID string          `json:"operation_id"`
		Operation   string          `json:"operation"`
		Arguments   json.RawMessage `json:"arguments"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.Arguments) == 0 {
		body.Arguments = json.RawMessage(`{}`)
	}
	result, err := a.service.Store.NativeCollaboration(r.Context(), capability.RunID, capability.SessionID, capability.AgentID, capability.GroupID, capability.Fence, body.Operation, body.OperationID, body.Arguments)
	if errors.Is(err, storage.ErrInactive) {
		problem(w, 409, "native_execution_inactive", "The native execution no longer holds this capability")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(result, '\n'))
}

// nativeDirectory is the read-only organizational view for the current Agent.
// It is deliberately available in a private chat too: a private Agent still has
// to answer "which groups am I in and who is there". Identity comes from the
// capability, so the caller cannot read another Agent's memberships.
func (a *API) nativeDirectory(w http.ResponseWriter, r *http.Request) {
	if !a.options.NativeDevelopment {
		problem(w, 409, "native_development_required", "Native directory is unavailable")
		return
	}
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		problem(w, 401, "unauthorized", "A run-scoped credential is required")
		return
	}
	capability, ok := a.service.ValidateNativeCapability(strings.TrimPrefix(header, "Bearer "))
	if !ok {
		problem(w, 401, "unauthorized", "The run-scoped credential is invalid or expired")
		return
	}
	directory, err := a.service.Store.NativeDirectory(r.Context(), owner, capability.AgentID)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, directory)
}
