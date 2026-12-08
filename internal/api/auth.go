package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"groupbot/internal/storage"
)

// apiTokenContextKey carries the resolved scoped token through a request. The
// Owner token sets nothing, so handlers treat "no token" as full Owner access.
type apiTokenContextKey struct{}

// requiredScope maps a request to the capability it needs. It is a closed table
// rather than a per-handler annotation so an endpoint added without an entry is
// denied instead of silently falling back to full access.
func requiredScope(r *http.Request) (scope string, conversation string, ok bool) {
	path, method := r.URL.Path, r.Method
	switch {
	case strings.HasPrefix(path, "/api/v1/agents"), strings.HasPrefix(path, "/api/v1/groups"),
		strings.HasPrefix(path, "/api/v1/profiles"), strings.HasPrefix(path, "/api/v1/tools"),
		strings.HasPrefix(path, "/api/v1/models"), strings.HasPrefix(path, "/api/v1/schedules"),
		strings.HasPrefix(path, "/api/v1/goals"), strings.HasPrefix(path, "/api/v1/tasks"),
		strings.HasPrefix(path, "/api/v1/memories"), strings.HasPrefix(path, "/api/v1/artifacts"),
		strings.HasPrefix(path, "/api/v1/approvals"), strings.HasPrefix(path, "/api/v1/jobs"),
		strings.HasPrefix(path, "/api/v1/mcp-servers"), strings.HasPrefix(path, "/api/v1/im-bindings"),
		strings.HasPrefix(path, "/api/v1/reflections"), strings.HasPrefix(path, "/api/v1/proposals"),
		strings.HasPrefix(path, "/api/v1/strategy"), strings.HasPrefix(path, "/api/v1/checkpoints"),
		strings.HasPrefix(path, "/api/v1/capabilities"), strings.HasPrefix(path, "/api/v1/cross-group"),
		strings.HasPrefix(path, "/api/v1/feishu-bindings"):
		return "manage", "", true
	case strings.HasPrefix(path, "/api/v1/usage"):
		return "usage", "", true
	case strings.HasPrefix(path, "/api/v1/human-inbox"):
		return "inbox", "", true
	case strings.HasPrefix(path, "/api/v1/messages/search"):
		return "read", "", true
	case strings.HasPrefix(path, "/api/v1/runs"):
		// Reading a Run is a read; cancelling or retrying it changes state.
		if method == http.MethodGet {
			return "read", "", true
		}
		return "send", "", true
	case strings.HasPrefix(path, "/api/v1/attachments"):
		return "read", "", true
	case strings.HasPrefix(path, "/api/v1/conversations"):
		if method == http.MethodGet {
			return "read", conversationFromPath(path), true
		}
		return "send", conversationFromPath(path), true
	}
	return "", "", false
}

// conversationFromPath extracts /api/v1/conversations/{id} without importing a
// router dependency; an empty result means the path has no single conversation.
func conversationFromPath(path string) string {
	rest := strings.TrimPrefix(path, "/api/v1/conversations/")
	if rest == path {
		return ""
	}
	if index := strings.Index(rest, "/"); index > 0 {
		return rest[:index]
	}
	return rest
}

// authenticate resolves either the Owner token or a scoped token. It returns the
// token (nil for the Owner) and whether the request may proceed.
func (a *API) authenticate(r *http.Request) (*storage.APIToken, bool, int, string) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return nil, false, http.StatusUnauthorized, "A bearer credential is required"
	}
	secret := strings.TrimPrefix(header, "Bearer ")
	// The Owner token is checked first and never treated as a scoped token, so a
	// scoped token cannot be confused with it even if a hash somehow matched.
	if a.token != "" && constantTimeEqual(secret, a.token) {
		return nil, true, 0, ""
	}
	item, err := a.service.Store.AuthenticateAPIToken(r.Context(), secret)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, false, http.StatusUnauthorized, "The bearer credential is invalid, expired or revoked"
		}
		return nil, false, http.StatusInternalServerError, "Could not verify the bearer credential"
	}
	scope, conversation, known := requiredScope(r)
	if !known {
		// An endpoint without a scope entry is denied: a new route must opt in
		// explicitly rather than inherit whatever the token happens to allow.
		return nil, false, http.StatusForbidden, "This endpoint is not available to scoped tokens"
	}
	if !item.HasScope(scope) {
		return nil, false, http.StatusForbidden, "The token does not have the required scope"
	}
	if conversation != "" && !item.AllowsConversation(conversation) {
		// A conversation-bound token cannot read or write another conversation,
		// which is what keeps a private chat out of reach.
		return nil, false, http.StatusForbidden, "The token is bound to a different conversation"
	}
	return &item, true, 0, ""
}

func constantTimeEqual(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	var diff byte
	for i := 0; i < len(left); i++ {
		diff |= left[i] ^ right[i]
	}
	return diff == 0
}

// withTokenContext attaches the resolved scoped token for handlers that need to
// narrow a query, such as the conversation list.
func withTokenContext(r *http.Request, token *storage.APIToken) *http.Request {
	if token == nil {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), apiTokenContextKey{}, token))
}

// scopedTokenFrom returns the request's scoped token, or nil for the Owner.
func scopedTokenFrom(r *http.Request) *storage.APIToken {
	token, _ := r.Context().Value(apiTokenContextKey{}).(*storage.APIToken)
	return token
}
