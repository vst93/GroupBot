package storage

import (
	"context"
	"errors"
	"testing"
)

func TestUnreadCountsOnlyAssistantMessagesAndNeverGoesBackwards(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	// The Owner's own message is theirs by definition; counting it would make a
	// badge appear the moment you type.
	send(t, s, c, "unread-user", "我的问题")
	counts, err := s.UnreadCounts(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if counts[c.ID].Unread != 0 {
		t.Fatalf("own message counted as unread: %+v", counts[c.ID])
	}

	// An assistant reply is unread until the Owner reaches it.
	if _, err = s.db.Exec("INSERT INTO messages(id,conversation_id,seq,role,content,created_at) VALUES('a1',?,2,'assistant','回答一',?)", c.ID, now()); err != nil {
		t.Fatal(err)
	}
	counts, err = s.UnreadCounts(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if counts[c.ID].Unread != 1 || counts[c.ID].LatestSeq != 2 {
		t.Fatalf("unread after reply: %+v", counts[c.ID])
	}
	if UnreadTotal(counts) != 1 {
		t.Fatalf("total: %d", UnreadTotal(counts))
	}

	// Reading through the first assistant message clears exactly that one.
	marked, err := s.MarkConversationRead(ctx, "owner", c.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if marked.Unread != 0 || marked.LastReadSeq != 2 {
		t.Fatalf("mark: %+v", marked)
	}
	if _, err = s.db.Exec("INSERT INTO messages(id,conversation_id,seq,role,content,created_at) VALUES('a2',?,3,'assistant','回答二',?)", c.ID, now()); err != nil {
		t.Fatal(err)
	}
	// A stale "mark read" from another tab must not un-read newer messages.
	marked, err = s.MarkConversationRead(ctx, "owner", c.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if marked.Unread != 1 || marked.LastReadSeq != 2 {
		t.Fatalf("stale mark moved the cursor backwards: %+v", marked)
	}
	// -1 means "through the newest message".
	marked, err = s.MarkConversationRead(ctx, "owner", c.ID, -1)
	if err != nil {
		t.Fatal(err)
	}
	if marked.Unread != 0 || marked.LastReadSeq != 3 {
		t.Fatalf("mark all: %+v", marked)
	}
	// A through_seq beyond the newest clamps instead of fabricating a cursor.
	marked, err = s.MarkConversationRead(ctx, "owner", c.ID, 999)
	if err != nil || marked.LastReadSeq != 3 {
		t.Fatalf("clamp: %+v %v", marked, err)
	}
	// Another owner cannot read or mark this conversation.
	if _, err = s.MarkConversationRead(ctx, "someone-else", c.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner mark: %v", err)
	}
	if other, err := s.UnreadCounts(ctx, "someone-else"); err != nil || len(other) != 0 {
		t.Fatalf("cross-owner counts: %+v %v", other, err)
	}
}

func TestUnreadExcludesArchivedConversations(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	archived, err := s.CreateConversation(ctx, "owner", c.AgentID, "Archived")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("INSERT INTO messages(id,conversation_id,seq,role,content,created_at) VALUES('arch-a1',?,1,'assistant','旧回答',?)", archived.ID, now()); err != nil {
		t.Fatal(err)
	}
	counts, err := s.UnreadCounts(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if counts[archived.ID].Unread != 1 {
		t.Fatalf("setup: %+v", counts[archived.ID])
	}
	if err = s.ArchiveConversation(ctx, "owner", archived.ID); err != nil {
		t.Fatal(err)
	}
	counts, err = s.UnreadCounts(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, present := counts[archived.ID]; present {
		t.Fatal("archived conversation still contributes a badge")
	}
}
