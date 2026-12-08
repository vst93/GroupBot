package storage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAPITokenIsHashedShownOnceAndScoped(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	item, secret, err := s.CreateAPIToken(ctx, "owner", APIToken{Name: "CI", Scopes: []string{"read", "send"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, "gb_") || len(secret) < 20 {
		t.Fatalf("secret shape: %q", secret)
	}
	// The plaintext must not be recoverable from storage.
	var stored string
	if err = s.db.QueryRow("SELECT token_hash FROM api_tokens WHERE id=?", item.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, secret) || stored == secret {
		t.Fatal("plaintext token stored")
	}
	if stored != hashAPIToken(secret) {
		t.Fatal("hash mismatch")
	}
	// Only metadata comes back from a list; never the hash or the secret.
	items, err := s.APITokens(ctx, "owner")
	if err != nil || len(items) != 1 {
		t.Fatalf("list: %+v %v", items, err)
	}
	if items[0].Scopes[0] != "read" || items[0].Scopes[1] != "send" {
		t.Fatalf("scopes: %+v", items[0].Scopes)
	}

	// Authentication resolves the scopes.
	resolved, err := s.AuthenticateAPIToken(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	if !resolved.HasScope("read") || resolved.HasScope("manage") {
		t.Fatalf("scope resolution: %+v", resolved.Scopes)
	}
	// An unknown secret is indistinguishable from a revoked one.
	if _, err = s.AuthenticateAPIToken(ctx, "gb_not-a-real-token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown secret: %v", err)
	}

	// Revocation is immediate and revision-bound.
	if _, err = s.RevokeAPIToken(ctx, "owner", item.ID, 2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale revoke accepted: %v", err)
	}
	if _, err = s.RevokeAPIToken(ctx, "owner", item.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AuthenticateAPIToken(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked token still authenticates: %v", err)
	}

	// Scopes are a closed set and an empty set is refused.
	if _, _, err = s.CreateAPIToken(ctx, "owner", APIToken{Name: "bad", Scopes: []string{"root"}}, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("unknown scope accepted: %v", err)
	}
	if _, _, err = s.CreateAPIToken(ctx, "owner", APIToken{Name: "empty"}, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("empty scopes accepted: %v", err)
	}
	// Duplicate scopes collapse rather than being stored twice.
	dup, _, err := s.CreateAPIToken(ctx, "owner", APIToken{Name: "dup", Scopes: []string{"read", "read"}}, 0)
	if err != nil || len(dup.Scopes) != 1 {
		t.Fatalf("dedupe: %+v %v", dup.Scopes, err)
	}
	_ = c
}

func TestAPITokenExpiryAndConversationBinding(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	other, err := s.CreateConversation(ctx, "owner", c.AgentID, "Private")
	if err != nil {
		t.Fatal(err)
	}
	bound, secret, err := s.CreateAPIToken(ctx, "owner", APIToken{Name: "one-chat", Scopes: []string{"read"}, ConversationID: c.ID}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if bound.AllowsConversation(c.ID) != true || bound.AllowsConversation(other.ID) != false {
		t.Fatal("conversation binding not enforced")
	}
	// An unbound token allows any conversation, which is the Owner's own view.
	unbound, _, err := s.CreateAPIToken(ctx, "owner", APIToken{Name: "all", Scopes: []string{"read"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !unbound.AllowsConversation(other.ID) {
		t.Fatal("unbound token restricted unexpectedly")
	}
	// A conversation that does not exist is refused rather than silently bound.
	if _, _, err = s.CreateAPIToken(ctx, "owner", APIToken{Name: "ghost", Scopes: []string{"read"}, ConversationID: "nope"}, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown conversation: %v", err)
	}

	// Expiry is enforced at authentication time.
	expired, expiredSecret, err := s.CreateAPIToken(ctx, "owner", APIToken{Name: "short", Scopes: []string{"read"}}, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	_ = expired
	time.Sleep(5 * time.Millisecond)
	if _, err = s.AuthenticateAPIToken(ctx, expiredSecret); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired token authenticated: %v", err)
	}
	_ = secret
}
