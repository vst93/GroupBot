package api

import (
	"errors"
	"net/http"

	"groupbot/internal/storage"
)

type mcpServerBody struct {
	Name             string            `json:"name"`
	Transport        string            `json:"transport"`
	Target           string            `json:"target"`
	Args             []string          `json:"args"`
	Headers          map[string]string `json:"headers"`
	Description      string            `json:"description"`
	Enabled          *bool             `json:"enabled"`
	ExpectedRevision int64             `json:"expected_revision"`
}

func (a *API) mcpServers(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.MCPServers(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}

func (a *API) createMCPServer(w http.ResponseWriter, r *http.Request) {
	var body mcpServerBody
	if !decode(w, r, &body) {
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	item, err := a.service.Store.CreateMCPServer(r.Context(), owner, storage.MCPServer{Name: body.Name, Transport: body.Transport, Target: body.Target, Args: body.Args, Headers: body.Headers, Description: body.Description, Enabled: enabled})
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 400, "invalid_mcp_server", "Provide a valid name, transport and target; auth headers must reference ${ENV} rather than embed a secret")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 201, item)
}

func (a *API) updateMCPServer(w http.ResponseWriter, r *http.Request) {
	var body mcpServerBody
	if !decode(w, r, &body) {
		return
	}
	if body.ExpectedRevision < 1 {
		problem(w, 400, "invalid_revision", "expected_revision is required")
		return
	}
	// Only the mutable fields are patched; name and transport stay fixed.
	patch := storage.MCPServer{Target: body.Target, Args: body.Args, Headers: body.Headers, Description: body.Description}
	if body.Enabled != nil {
		patch.Enabled = *body.Enabled
	}
	item, err := a.service.Store.UpdateMCPServer(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision, patch)
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 409, "mcp_server_conflict", "The server changed since it was read, or the patch is invalid; refresh and retry")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, item)
}

func (a *API) deleteMCPServer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	err := a.service.Store.DeleteMCPServer(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision)
	if errors.Is(err, storage.ErrNotFound) {
		problem(w, 404, "mcp_server_not_found", "The server does not exist or its revision changed")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	w.WriteHeader(204)
}
