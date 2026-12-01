package api

import (
	"net/http"
	"strings"
)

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
		OperationID string `json:"operation_id"`
		Operation   string `json:"operation"`
	}
	if !decode(w, r, &body) {
		return
	}
	result, err := a.service.Store.NativeCollaborationQuery(r.Context(), capability.RunID, capability.SessionID, capability.AgentID, capability.GroupID, capability.Fence, body.Operation, body.OperationID)
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(result, '\n'))
}
