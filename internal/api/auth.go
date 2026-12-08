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

// scopeRequirement is what one endpoint needs. anyOf lets a read endpoint accept
// either the narrow read capability or the broader one that also grants it, so a
// knowledge token can read governance without a manage token losing access.
type scopeRequirement struct {
	anyOf        []string
	conversation string
	// collectionWrite marks a request that creates a resource with no
	// conversation in its path. A bound token cannot express which conversation
	// such a resource belongs to, so it is refused rather than guessed.
	collectionWrite bool
}

// conversationBoundPaths are the only paths a conversation-bound token may use.
// Everything else is denied rather than filtered, because a token bound to one
// conversation has no business reading group governance, agents or schedules at
// all; filtering them would still expose group names and structure.
var conversationBoundPaths = []string{
	"/api/v1/conversations",
	"/api/v1/messages",
	"/api/v1/runs",
	"/api/v1/attachments",
}

// requiredScope maps a request to the capability it needs. It is a closed table
// rather than a per-handler annotation so an endpoint added without an entry is
// denied instead of silently falling back to full access.
func requiredScope(r *http.Request) (scopeRequirement, bool) {
	path, method := r.URL.Path, r.Method
	switch {
	case strings.HasPrefix(path, "/api/v1/messages/search"):
		return scopeRequirement{anyOf: []string{"read"}}, true
	case strings.HasPrefix(path, "/api/v1/runs"):
		// Reading a Run is a read; cancelling or retrying it changes state.
		if method == http.MethodGet {
			return scopeRequirement{anyOf: []string{"read"}}, true
		}
		return scopeRequirement{anyOf: []string{"send"}}, true
	case strings.HasPrefix(path, "/api/v1/attachments"):
		return scopeRequirement{anyOf: []string{"read"}}, true
	case strings.HasPrefix(path, "/api/v1/conversations"):
		// A collection write has no conversation in the path, so it cannot be
		// bound-checked: creating a conversation would let a bound token place
		// state outside its binding. Such a request is refused for bound tokens.
		collectionWrite := method != http.MethodGet && conversationFromPath(path) == ""
		if method == http.MethodGet {
			return scopeRequirement{anyOf: []string{"read"}, conversation: conversationFromPath(path)}, true
		}
		return scopeRequirement{anyOf: []string{"send"}, conversation: conversationFromPath(path), collectionWrite: collectionWrite}, true
	case strings.HasPrefix(path, "/api/v1/usage"):
		return scopeRequirement{anyOf: []string{"usage"}}, true
	case strings.HasPrefix(path, "/api/v1/human-inbox"):
		return scopeRequirement{anyOf: []string{"inbox"}}, true
	// Group knowledge and governance are readable with the knowledge capability.
	// Without this branch the scope existed in the catalogue and in the UI but no
	// route ever accepted it, so a knowledge-only token could do nothing.
	case isKnowledgeRead(path, method):
		return scopeRequirement{anyOf: []string{"knowledge", "manage"}}, true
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
		return scopeRequirement{anyOf: []string{"manage"}}, true
	}
	return scopeRequirement{}, false
}

// isKnowledgeRead lists the governance endpoints that only read state. Writes to
// the same resources still need manage, so knowledge cannot mutate anything.
func isKnowledgeRead(path, method string) bool {
	if method != http.MethodGet {
		return false
	}
	for _, suffix := range []string{"/charter", "/blackboard", "/proposals", "/capabilities", "/reflections", "/checkpoint", "/checkpoint/history", "/reflection-control", "/mission"} {
		if strings.HasPrefix(path, "/api/v1/groups/") && strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return strings.HasPrefix(path, "/api/v1/groups/") && strings.HasSuffix(path, "/capabilities/discover")
}

// allowsAnyScope reports whether the token holds at least one of the required
// capabilities.
func allowsAnyScope(token storage.APIToken, anyOf []string) bool {
	for _, scope := range anyOf {
		if token.HasScope(scope) {
			return true
		}
	}
	return false
}

// conversationBoundAllowed reports whether a conversation-bound token may touch
// this path at all.
func conversationBoundAllowed(path string) bool {
	for _, prefix := range conversationBoundPaths {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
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
	requirement, known := requiredScope(r)
	if !known {
		// An endpoint without a scope entry is denied: a new route must opt in
		// explicitly rather than inherit whatever the token happens to allow.
		return nil, false, http.StatusForbidden, "This endpoint is not available to scoped tokens"
	}
	if !allowsAnyScope(item, requirement.anyOf) {
		return nil, false, http.StatusForbidden, "The token does not have the required scope"
	}
	if item.ConversationID != "" && !conversationBoundAllowed(r.URL.Path) {
		// A bound token is confined to conversation resources. Letting it reach
		// group or agent endpoints and filtering rows afterwards would still leak
		// names and structure, so the whole path class is refused.
		return nil, false, http.StatusForbidden, "A conversation-bound token cannot use this endpoint"
	}
	if requirement.collectionWrite && item.ConversationID != "" {
		return nil, false, http.StatusForbidden, "A conversation-bound token cannot create a conversation"
	}
	if requirement.conversation != "" && !item.AllowsConversation(requirement.conversation) {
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

// conversationReadable enforces a conversation-bound token for endpoints that
// resolve their own resource. The handler must call it after loading the record,
// because only it knows which conversation the record belongs to. Returning
// false must produce a 403, never a 404: the binding is a property of the token,
// not evidence about the record.
func conversationReadable(r *http.Request, conversationID string) bool {
	token := scopedTokenFrom(r)
	if token == nil {
		return true
	}
	return token.AllowsConversation(conversationID)
}
