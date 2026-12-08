package storage

import (
	"context"
	"errors"
	"testing"
)

func TestIMBindingsGeneralizeFeishuAndKeepOneChatPerGroup(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	// A legacy Feishu binding must be visible through the generalized table, so
	// an existing deployment does not lose its configuration. The fixture uses
	// the legacy migration line, which is pinned before feishu_bindings exists,
	// so create that table the way a real 034 deployment would have it.
	if _, err := s.db.Exec(`CREATE TABLE feishu_bindings (
		id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, group_id TEXT NOT NULL,
		chat_id TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active',
		revision INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL, UNIQUE(owner_id,chat_id))`); err != nil {
		t.Fatal(err)
	}
	legacy, err := s.BindFeishuGroup(ctx, "owner", g.ID, "feishu-chat-1")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ensureIMBindings(ctx); err != nil {
		t.Fatal(err)
	}
	items, err := s.IMBindings(ctx, "owner", g.ID, "feishu")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.ID == legacy.ID && item.Platform == "feishu" && item.Status == "active" {
			found = true
		}
	}
	if !found {
		t.Fatalf("legacy binding not migrated: %+v", items)
	}

	// A second platform is a first-class citizen with the same lifecycle.
	other, err := s.CreateGroup(ctx, "owner", "Second", []string{agents[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	tg, err := s.BindIMGroup(ctx, "owner", "telegram", other.ID, "-1001234567890")
	if err != nil {
		t.Fatal(err)
	}
	if tg.Platform != "telegram" || tg.Status != "active" || tg.Revision != 1 {
		t.Fatalf("telegram binding: %+v", tg)
	}
	// Platform names are a closed set: a typo must not create a binding that no
	// verifier will ever authenticate.
	if _, err = s.BindIMGroup(ctx, "owner", "unknown-im", other.ID, "x"); !errors.Is(err, ErrConflict) {
		t.Fatalf("unknown platform accepted: %v", err)
	}
	// The same chat id on different platforms is a different binding.
	if _, err = s.BindIMGroup(ctx, "owner", "dingtalk", other.ID, "-1001234567890"); err != nil {
		t.Fatalf("same chat id on another platform: %v", err)
	}
	// The same chat cannot move to another Group while active.
	if _, err = s.BindIMGroup(ctx, "owner", "telegram", g.ID, "-1001234567890"); !errors.Is(err, ErrConflict) {
		t.Fatalf("active chat re-pointed: %v", err)
	}
	// Revoke then re-bind revives the same record with a new revision.
	revoked, err := s.RevokeIMBinding(ctx, "owner", tg.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Status != "revoked" || revoked.Revision != 2 {
		t.Fatalf("revoke: %+v", revoked)
	}
	if _, err = s.RevokeIMBinding(ctx, "owner", tg.ID, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revoke accepted: %v", err)
	}
	revived, err := s.BindIMGroup(ctx, "owner", "telegram", other.ID, "-1001234567890")
	if err != nil {
		t.Fatal(err)
	}
	if revived.Status != "active" || revived.Revision != 3 || revived.ID != tg.ID {
		t.Fatalf("revive: %+v", revived)
	}
	// Another owner sees none of it.
	if _, err = s.IMBindings(ctx, "someone-else", g.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner list: %v", err)
	}
}

func TestIMIngestIsIdempotentAndRequiresAnActiveBinding(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	if _, err := s.BindIMGroup(ctx, "owner", "dingtalk", g.ID, "cid-1"); err != nil {
		t.Fatal(err)
	}
	msg, runs, replayed, err := s.IngestIMMessage(ctx, "owner", "dingtalk", "msg-1", "cid-1", "请看一下")
	if err != nil {
		t.Fatal(err)
	}
	if replayed || len(runs) == 0 || msg.Content != "[DingTalk] 请看一下" {
		t.Fatalf("ingest: %+v runs=%d replayed=%v", msg, len(runs), replayed)
	}
	// The same platform event id is an idempotency key: a retry creates no Run.
	_, secondRuns, replayed, err := s.IngestIMMessage(ctx, "owner", "dingtalk", "msg-1", "cid-1", "请看一下")
	if err != nil || !replayed || len(secondRuns) != len(runs) {
		t.Fatalf("retry created work: replayed=%v runs=%d err=%v", replayed, len(secondRuns), err)
	}
	// An unbound chat is not routed at all.
	if _, _, _, err = s.IngestIMMessage(ctx, "owner", "dingtalk", "msg-2", "cid-unknown", "hi"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unbound chat routed: %v", err)
	}
	// A revoked binding stops routing immediately.
	items, err := s.IMBindings(ctx, "owner", g.ID, "dingtalk")
	if err != nil || len(items) != 1 {
		t.Fatalf("bindings: %+v %v", items, err)
	}
	if _, err = s.RevokeIMBinding(ctx, "owner", items[0].ID, items[0].Revision); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.IngestIMMessage(ctx, "owner", "dingtalk", "msg-3", "cid-1", "after revoke"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked binding still routed: %v", err)
	}
	_ = agents
}
