package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"groupbot/internal/storage"
)

// Token management is Owner-only. A scoped token can never mint or revoke
// tokens, because that would let a limited credential escalate itself.
func (a *API) requireOwnerToken(w http.ResponseWriter, r *http.Request) bool {
	if scopedTokenFrom(r) != nil {
		problem(w, 403, "owner_only", "Token management requires the Owner token")
		return false
	}
	return true
}

func (a *API) apiTokens(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwnerToken(w, r) {
		return
	}
	items, err := a.service.Store.APITokens(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items, "scopes": []string{"read", "send", "manage", "inbox", "usage", "knowledge"}})
}

func (a *API) createAPIToken(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwnerToken(w, r) {
		return
	}
	var body struct {
		Name           string   `json:"name"`
		Scopes         []string `json:"scopes"`
		ConversationID string   `json:"conversation_id"`
		ExpiresInDays  int      `json:"expires_in_days"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.ExpiresInDays < 0 || body.ExpiresInDays > 365 {
		problem(w, 400, "invalid_expiry", "expires_in_days must be 0 (no expiry) or 1..365")
		return
	}
	ttl := time.Duration(0)
	if body.ExpiresInDays > 0 {
		ttl = time.Duration(body.ExpiresInDays) * 24 * time.Hour
	}
	item, secret, err := a.service.Store.CreateAPIToken(r.Context(), owner, storage.APIToken{
		Name:           strings.TrimSpace(body.Name),
		Scopes:         body.Scopes,
		ConversationID: body.ConversationID,
	}, ttl)
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 400, "invalid_token", "Provide a name and at least one known scope")
		return
	}
	if errors.Is(err, storage.ErrNotFound) {
		problem(w, 404, "conversation_not_found", "The conversation does not exist")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	// The plaintext is returned exactly once; no endpoint can read it back.
	write(w, 201, map[string]any{"token": item, "secret": secret, "notice": "This secret is shown once and cannot be retrieved later."})
}

func (a *API) revokeAPIToken(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwnerToken(w, r) {
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.RevokeAPIToken(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision)
	if errors.Is(err, storage.ErrNotFound) {
		problem(w, 404, "token_not_found", "The token does not exist, is already revoked, or its revision changed")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, item)
}
