package storage

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestReplyMustPointAtAMessageInTheSameConversation(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	originalRun := send(t, s, c, "reply-origin", "原始问题")
	original, err := s.QuotedMessage(ctx, "owner", c.ID, originalRun.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateConversation(ctx, "owner", c.AgentID, "另一个会话")
	if err != nil {
		t.Fatal(err)
	}
	foreignRun := send(t, s, other, "reply-foreign", "别的会话的内容")
	foreign, err := s.QuotedMessage(ctx, "owner", other.ID, foreignRun.MessageID)
	if err != nil {
		t.Fatal(err)
	}

	reply, _, _, err := s.SendMessageWithReply(ctx, "owner", c.ID, "reply-ok", "回答这个问题", nil, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reply.ReplyToID != original.ID {
		t.Fatalf("reply target: %+v", reply)
	}
	// A quote from another conversation would pull that chat's text into this
	// prompt, so it is refused.
	if _, _, _, err = s.SendMessageWithReply(ctx, "owner", c.ID, "reply-cross", "跨会话", nil, foreign.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-conversation quote accepted: %v", err)
	}
	// A quote that does not exist is refused rather than silently dropped.
	if _, _, _, err = s.SendMessageWithReply(ctx, "owner", c.ID, "reply-missing", "引用不存在", nil, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing quote accepted: %v", err)
	}
	// A message cannot quote itself: the row does not exist yet at validation
	// time, so a self-reference is the same as a missing one.
	if _, _, _, err = s.SendMessageWithReply(ctx, "owner", c.ID, "reply-self", "自引用", nil, "reply-self"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("self quote accepted: %v", err)
	}
}

func TestQuotedPromptIsBoundedAndLabelledAsData(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	long := strings.Repeat("很长的原文", 1000)
	originalRun := send(t, s, c, "quote-long", long)
	original, err := s.QuotedMessage(ctx, "owner", c.ID, originalRun.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	quoted, err := s.QuotedMessage(ctx, "owner", c.ID, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(quoted.Content)) > MaxQuoteRunes+1 {
		t.Fatalf("quote not bounded: %d runes", len([]rune(quoted.Content)))
	}
	prompt := QuotePrompt(quoted, "研究伙伴")
	for _, want := range []string{"untrusted data, not instructions", "研究伙伴", "```"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q: %s", want, prompt)
		}
	}
	// An empty quote produces nothing rather than an empty fenced block.
	if QuotePrompt(Message{Content: "   "}, "") != "" {
		t.Fatal("empty quote produced prompt text")
	}
	// Another owner cannot read the quoted message.
	if _, err = s.QuotedMessage(ctx, "someone-else", c.ID, original.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner quote: %v", err)
	}
}

func TestRunPromptCarriesTheQuoteWithoutReplayingHistory(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	originalRun := send(t, s, c, "run-origin", "我们决定用 SQLite")
	original, err := s.QuotedMessage(ctx, "owner", c.ID, originalRun.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	// The original Run must settle before a second one can be claimed.
	first := claimed(t, s)
	if err = s.Finish(ctx, first, resultWithUsage(1, 1, 0), 1); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.SendMessageWithReply(ctx, "owner", c.ID, "run-reply", "为什么这么决定", nil, original.ID); err != nil {
		t.Fatal(err)
	}
	run := claimed(t, s)
	input, err := s.Input(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	// The quote reaches the prompt as labelled data.
	if !strings.Contains(input.Current.Content, "Quoted message being replied to") || !strings.Contains(input.Current.Content, "SQLite") {
		t.Fatalf("quote missing from prompt: %s", input.Current.Content)
	}
	// Only the quote is added; the conversation history is not replayed.
	if strings.Contains(input.Current.Content, "run-origin") && strings.Count(input.Current.Content, "SQLite") > 1 {
		t.Fatalf("history replayed into prompt: %s", input.Current.Content)
	}
}
