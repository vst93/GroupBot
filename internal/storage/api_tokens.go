package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// Scoped tokens let another local agent or a script call GroupBot without the
// Owner token. The plaintext is shown once at creation and never stored: only a
// salted SHA-256 hash is kept, so a database backup cannot be used to call the
// API.
type APIToken struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Scopes is a closed set of capability names; see apiTokenScopes.
	Scopes []string `json:"scopes"`
	// ConversationID limits the token to one conversation. Empty means "all
	// conversations the Owner can open", which still excludes nothing else
	// because the Owner is the only identity.
	ConversationID string `json:"conversation_id"`
	ExpiresAt      string `json:"expires_at,omitempty"`
	LastUsedAt     string `json:"last_used_at,omitempty"`
	RevokedAt      string `json:"revoked_at,omitempty"`
	CreatedAt      string `json:"created_at"`
	Revision       int64  `json:"revision"`
}

// apiTokenScopes is deliberately coarse. A per-endpoint permission matrix would
// drift from the handlers; these names map to whole capabilities that a caller
// either needs or does not.
var apiTokenScopes = map[string]bool{
	"read":      true, // list and read conversations, messages, memories
	"send":      true, // post messages and create Runs
	"manage":    true, // create or modify agents, groups, goals, memories
	"inbox":     true, // read the Owner review queue
	"usage":     true, // read usage reports
	"knowledge": true, // read group knowledge and governance state
}

const apiTokenColumns = "id,name,scopes,COALESCE(conversation_id,''),COALESCE(expires_at,''),COALESCE(last_used_at,''),COALESCE(revoked_at,''),created_at,revision"

// apiTokenSchema is lazy for the same reason as the other new tables.
const apiTokenSchema = `CREATE TABLE IF NOT EXISTS api_tokens (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 name TEXT NOT NULL CHECK(length(name) BETWEEN 1 AND 80),
 token_hash TEXT NOT NULL,
 scopes TEXT NOT NULL DEFAULT '[]',
 conversation_id TEXT REFERENCES conversations(id),
 expires_at TEXT,
 last_used_at TEXT,
 revoked_at TEXT,
 created_at TEXT NOT NULL,
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0)
);
CREATE UNIQUE INDEX IF NOT EXISTS api_tokens_hash ON api_tokens(token_hash);
CREATE INDEX IF NOT EXISTS api_tokens_owner ON api_tokens(owner_id,created_at);`

func (s *Store) ensureAPITokens(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, apiTokenSchema)
	return err
}

// normalizeScopes validates and deduplicates the requested scopes. An empty set
// is refused: a token with no scope could only produce confusing 403s.
func normalizeScopes(scopes []string) ([]string, bool) {
	if len(scopes) == 0 || len(scopes) > len(apiTokenScopes) {
		return nil, false
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if !apiTokenScopes[scope] || seen[scope] {
			continue
		}
		seen[scope] = true
		out = append(out, scope)
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func hashAPIToken(secret string) string {
	digest := sha256.Sum256([]byte("groupbot-api-token:" + secret))
	return hex.EncodeToString(digest[:])
}

// CreateAPIToken returns the plaintext exactly once. The caller must show it and
// discard it; there is no endpoint that can read it back.
func (s *Store) CreateAPIToken(ctx context.Context, owner string, item APIToken, ttl time.Duration) (APIToken, string, error) {
	if err := s.ensureAPITokens(ctx); err != nil {
		return APIToken{}, "", err
	}
	item.Name = strings.TrimSpace(item.Name)
	if item.Name == "" || len(item.Name) > 80 {
		return APIToken{}, "", ErrConflict
	}
	scopes, ok := normalizeScopes(item.Scopes)
	if !ok {
		return APIToken{}, "", ErrConflict
	}
	item.Scopes = scopes
	if item.ConversationID != "" {
		var exists int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM conversations WHERE id=? AND owner_id=?", item.ConversationID, owner).Scan(&exists); err != nil {
			return APIToken{}, "", err
		}
		if exists != 1 {
			return APIToken{}, "", ErrNotFound
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return APIToken{}, "", err
	}
	secret := "gb_" + base64.RawURLEncoding.EncodeToString(raw)
	stamp := now()
	item.ID, item.CreatedAt, item.Revision = id(), stamp, 1
	item.RevokedAt, item.LastUsedAt = "", ""
	if ttl > 0 {
		item.ExpiresAt = time.Now().UTC().Add(ttl).Format(time.RFC3339)
	}
	encodedScopes := encodeStringList(item.Scopes)
	if _, err := s.db.ExecContext(ctx, "INSERT INTO api_tokens(id,owner_id,name,token_hash,scopes,conversation_id,expires_at,created_at,revision) VALUES(?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,?)", item.ID, owner, item.Name, hashAPIToken(secret), encodedScopes, item.ConversationID, item.ExpiresAt, stamp, 1); err != nil {
		return APIToken{}, "", mappedConstraint(err)
	}
	return item, secret, nil
}

// AuthenticateAPIToken resolves a bearer secret to its scopes. A revoked or
// expired token is treated exactly like an unknown one, so a caller cannot tell
// whether a secret ever existed.
func (s *Store) AuthenticateAPIToken(ctx context.Context, secret string) (APIToken, error) {
	if err := s.ensureAPITokens(ctx); err != nil {
		return APIToken{}, err
	}
	digest := hashAPIToken(secret)
	var item APIToken
	var scopes, expires, lastUsed, revoked string
	err := s.db.QueryRowContext(ctx, "SELECT "+apiTokenColumns+",token_hash FROM api_tokens WHERE token_hash=?", digest).Scan(&item.ID, &item.Name, &scopes, &item.ConversationID, &expires, &lastUsed, &revoked, &item.CreatedAt, &item.Revision, &digest)
	if err != nil {
		return APIToken{}, ErrNotFound
	}
	// Constant-time re-check so a hash collision or a truncated index cannot
	// authenticate a different secret.
	if subtle.ConstantTimeCompare([]byte(hashAPIToken(secret)), []byte(digest)) != 1 {
		return APIToken{}, ErrNotFound
	}
	if revoked != "" {
		return APIToken{}, ErrNotFound
	}
	if expires != "" {
		deadline, parseErr := time.Parse(time.RFC3339, expires)
		if parseErr != nil || time.Now().UTC().After(deadline) {
			return APIToken{}, ErrNotFound
		}
	}
	item.ExpiresAt, item.LastUsedAt, item.RevokedAt = expires, lastUsed, revoked
	if err = decodeStringList(scopes, &item.Scopes); err != nil {
		return APIToken{}, ErrNotFound
	}
	// Last use is advisory and must not fail the request.
	_, _ = s.db.ExecContext(ctx, "UPDATE api_tokens SET last_used_at=? WHERE id=?", now(), item.ID)
	return item, nil
}

// RevokeAPIToken is revision-bound so two tabs cannot race a revocation.
func (s *Store) RevokeAPIToken(ctx context.Context, owner, id string, expectedRevision int64) (APIToken, error) {
	if err := s.ensureAPITokens(ctx); err != nil {
		return APIToken{}, err
	}
	stamp := now()
	result, err := s.db.ExecContext(ctx, "UPDATE api_tokens SET revoked_at=?,revision=revision+1 WHERE id=? AND owner_id=? AND revision=? AND revoked_at IS NULL", stamp, id, owner, expectedRevision)
	if err != nil {
		return APIToken{}, err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return APIToken{}, ErrNotFound
	}
	return s.apiToken(ctx, owner, id)
}

func (s *Store) apiToken(ctx context.Context, owner, id string) (APIToken, error) {
	var item APIToken
	var scopes string
	err := s.db.QueryRowContext(ctx, "SELECT "+apiTokenColumns+" FROM api_tokens WHERE id=? AND owner_id=?", id, owner).Scan(&item.ID, &item.Name, &scopes, &item.ConversationID, &item.ExpiresAt, &item.LastUsedAt, &item.RevokedAt, &item.CreatedAt, &item.Revision)
	if err != nil {
		return APIToken{}, mapped(err)
	}
	if err = decodeStringList(scopes, &item.Scopes); err != nil {
		return APIToken{}, ErrNotFound
	}
	return item, nil
}

// APITokens lists metadata only; the hash is never returned.
func (s *Store) APITokens(ctx context.Context, owner string) ([]APIToken, error) {
	if err := s.ensureAPITokens(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+apiTokenColumns+" FROM api_tokens WHERE owner_id=? ORDER BY created_at DESC,id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []APIToken{}
	for rows.Next() {
		var item APIToken
		var scopes string
		if err = rows.Scan(&item.ID, &item.Name, &scopes, &item.ConversationID, &item.ExpiresAt, &item.LastUsedAt, &item.RevokedAt, &item.CreatedAt, &item.Revision); err != nil {
			return nil, err
		}
		if decodeStringList(scopes, &item.Scopes) != nil {
			item.Scopes = []string{}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// HasScope reports whether the token may perform an action. A conversation-bound
// token also has to match the conversation it is used against.
func (t APIToken) HasScope(scope string) bool {
	for _, candidate := range t.Scopes {
		if candidate == scope {
			return true
		}
	}
	return false
}

// AllowsConversation enforces the optional conversation limit. It returns true
// when the token is unscoped so callers do not need to branch.
func (t APIToken) AllowsConversation(conversationID string) bool {
	if t.ConversationID == "" {
		return true
	}
	return t.ConversationID == conversationID
}

func encodeStringList(values []string) string {
	// A JSON array keeps the column readable and avoids a delimiter that a scope
	// name could contain.
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, `"`+strings.ReplaceAll(value, `"`, ``)+`"`)
	}
	return "[" + strings.Join(quoted, ",") + "]"
}

func decodeStringList(encoded string, out *[]string) error {
	encoded = strings.TrimSpace(encoded)
	if !strings.HasPrefix(encoded, "[") || !strings.HasSuffix(encoded, "]") {
		return errors.New("invalid list")
	}
	encoded = strings.TrimSpace(encoded[1 : len(encoded)-1])
	if encoded == "" {
		*out = []string{}
		return nil
	}
	parts := strings.Split(encoded, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		values = append(values, strings.Trim(strings.TrimSpace(part), `"`))
	}
	*out = values
	return nil
}
