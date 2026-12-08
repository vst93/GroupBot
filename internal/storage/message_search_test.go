package storage

import (
	"context"
	"strings"
	"testing"
)

func TestSearchMessagesFindsChineseSubstringsWithinOwnerScope(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	other, err := s.CreateConversation(ctx, "owner", c.AgentID, "另一个会话")
	if err != nil {
		t.Fatal(err)
	}
	send(t, s, c, "search-one", "请记住我是 v，项目代号是萤火")
	send(t, s, c, "search-two", "无关内容")
	send(t, s, other, "search-three", "这里也提到萤火但没有 v")
	// A conversation archived by the Owner must not surface in search results.
	archived, err := s.CreateConversation(ctx, "owner", c.AgentID, "归档会话")
	if err != nil {
		t.Fatal(err)
	}
	// Insert directly: a queued Run would block archiving, and this test is about
	// search scope rather than the send path.
	if _, err = s.db.Exec("INSERT INTO messages(id,conversation_id,seq,role,content,created_at) VALUES('archived-message',?,1,'user','萤火在归档会话里',?)", archived.ID, now()); err != nil {
		t.Fatal(err)
	}
	if err = s.ArchiveConversation(ctx, "owner", archived.ID); err != nil {
		t.Fatal(err)
	}

	hits, err := s.SearchMessages(ctx, "owner", "萤火", 20)
	if err != nil {
		t.Fatal(err)
	}
	// Trigram FTS needs three characters; a two-character Chinese query must
	// still match, which is the common case in Chinese chat.
	if len(hits) != 2 {
		t.Fatalf("hits=%d %+v", len(hits), hits)
	}
	for _, hit := range hits {
		if hit.ConversationID == archived.ID {
			t.Fatal("archived conversation surfaced in search")
		}
		if hit.ConversationTitle == "" {
			t.Fatal("hit has no conversation title")
		}
	}
	// A query longer than three characters goes through the trigram index.
	if hits, err = s.SearchMessages(ctx, "owner", "项目代号", 20); err != nil || len(hits) != 1 {
		t.Fatalf("trigram search: %+v %v", hits, err)
	}
	// Other owners see nothing, even with an identical query.
	if _, err = s.SearchMessages(ctx, "someone-else", "萤火", 20); err == nil {
		// A missing owner has no conversations, so an empty result is correct.
		if hits, _ := s.SearchMessages(ctx, "someone-else", "萤火", 20); len(hits) != 0 {
			t.Fatalf("cross-owner leak: %+v", hits)
		}
	}
	// The preview is bounded so one long message cannot dominate a result list.
	send(t, s, c, "search-long", "萤火"+strings.Repeat("很长的内容", 200))
	hits, err = s.SearchMessages(ctx, "owner", "萤火", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, hit := range hits {
		if len([]rune(hit.Content)) > 241 {
			t.Fatalf("preview not bounded: %d runes", len([]rune(hit.Content)))
		}
	}
	if _, err = s.SearchMessages(ctx, "owner", "", 20); err == nil {
		t.Fatal("empty query accepted")
	}
}
