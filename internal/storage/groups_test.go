package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"groupbot/internal/runtime"
)

func groupFixture(t *testing.T) (*Store, Group, []Agent) {
	t.Helper()
	s, c := fixture(t)
	ctx := context.Background()
	first, err := s.Agent(ctx, "owner", c.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	agents := []Agent{first}
	ids := []string{first.ID}
	for i := 1; i < 5; i++ {
		a, err := s.CreateAgent(ctx, "owner", fmt.Sprintf("Member %d", i), "", "mock")
		if err != nil {
			t.Fatal(err)
		}
		agents = append(agents, a)
		ids = append(ids, a.ID)
	}
	g, err := s.CreateGroup(ctx, "owner", "Team", ids)
	if err != nil {
		t.Fatal(err)
	}
	return s, g, agents
}
func groupSend(t *testing.T, s *Store, conversation, key, text string, mentions ...string) []Run {
	t.Helper()
	_, runs, _, err := s.SendMessage(context.Background(), "owner", conversation, key, text, mentions)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}
func TestFiveMemberRoutingAndConcurrentFanoutIdempotency(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	ordinary := groupSend(t, s, g.MainConversationID, "ordinary", "No leader required")
	if len(ordinary) != 1 || ordinary[0].AgentID != agents[0].ID {
		t.Fatalf("ordinary message woke wrong members: %+v", ordinary)
	}
	mentioned := groupSend(t, s, g.MainConversationID, "mention", "Only the target", agents[4].ID)
	if len(mentioned) != 1 || mentioned[0].AgentID != agents[4].ID {
		t.Fatalf("mention woke wrong members: %+v", mentioned)
	}
	for _, a := range agents[1:4] {
		inbox, err := s.Inbox(ctx, "owner", a.ID, 0, 100)
		if err != nil || len(inbox) != 2 || inbox[0].State != "unread" || inbox[1].State != "unread" {
			t.Fatalf("ambient delivery lost or invoked: %+v %v", inbox, err)
		}
	}
	var wg sync.WaitGroup
	ids := make(chan string, 16)
	errs := make(chan error, 16)
	for range 16 {
		wg.Go(func() {
			_, runs, _, err := s.SendMessage(ctx, "owner", g.MainConversationID, "fanout", "Two targets", []string{agents[1].ID, agents[2].ID, agents[1].ID})
			if err != nil {
				errs <- err
				return
			}
			if len(runs) != 2 {
				errs <- fmt.Errorf("fanout size %d", len(runs))
				return
			}
			ids <- runs[0].ID + ":" + runs[1].ID
		})
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	first := ""
	for pair := range ids {
		if first == "" {
			first = pair
		}
		if first != pair {
			t.Fatal("concurrent retries produced different runs")
		}
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM runs WHERE group_id=?", g.ID).Scan(&count); err != nil || count != 4 {
		t.Fatalf("unexpected wake count %d %v", count, err)
	}
	if _, _, _, err := s.SendMessage(ctx, "owner", g.MainConversationID, "fanout", "Two targets", []string{agents[3].ID}); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry changed recipients: %v", err)
	}
	leader := agents[3].ID
	if _, err := s.UpdateGroup(ctx, "owner", g.ID, nil, &leader); err != nil {
		t.Fatal(err)
	}
	fallback := groupSend(t, s, g.MainConversationID, "leader", "Use leader")
	if len(fallback) != 1 || fallback[0].AgentID != leader {
		t.Fatal("leader preference ignored")
	}
}
func TestGroupOwnershipMembershipAndSessionBoundaries(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	other, err := s.CreateAgent(ctx, "other", "Private", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, other.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-owner member admitted")
	}
	if _, err = s.Group(ctx, "other", g.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign group visible")
	}
	if _, _, _, err = s.SendMessage(ctx, "other", g.MainConversationID, "bad", "forged", nil); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign message accepted")
	}
	outsider, err := s.CreateAgent(ctx, "owner", "Not a member", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", g.MainConversationID, "bad-target", "not visible", []string{outsider.ID}); !errors.Is(err, ErrNotFound) {
		t.Fatal("non-member mention accepted")
	}
	runs := groupSend(t, s, g.MainConversationID, "main", "MAIN_PRIVATE_CANARY", agents[0].ID)
	if err = s.SetMember(ctx, "owner", g.ID, agents[0].ID, false); !errors.Is(err, ErrConflict) {
		t.Fatal("busy membership revoked without stopping execution")
	}
	second, err := s.CreateGroup(ctx, "owner", "Other team", []string{agents[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	otherRuns := groupSend(t, s, second.MainConversationID, "second", "OTHER_GROUP_CANARY")
	thread, err := s.CreateThread(ctx, "owner", g.ID, "Focused topic")
	if err != nil {
		t.Fatal(err)
	}
	threadRuns := groupSend(t, s, thread.ID, "thread", "THREAD_ONLY", agents[0].ID)
	private, err := s.CreateConversation(ctx, "owner", agents[0].ID, "Private")
	if err != nil {
		t.Fatal(err)
	}
	privateRun := send(t, s, private, "private", "PRIVATE_CANARY")
	sessions := map[string]bool{}
	for _, r := range []Run{runs[0], otherRuns[0], threadRuns[0], privateRun} {
		if sessions[r.SessionID] {
			t.Fatal("session shared across scopes")
		}
		sessions[r.SessionID] = true
	}
	input, err := s.Input(ctx, threadRuns[0])
	if err != nil || len(input.History) != 0 || input.Current.Content != "THREAD_ONLY" {
		t.Fatalf("sibling history leaked: %+v %v", input, err)
	}
	if _, err = s.Cancel(ctx, "owner", runs[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Cancel(ctx, "owner", threadRuns[0].ID); err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, agents[0].ID, false); err != nil {
		t.Fatal(err)
	}
	items, err := s.Inbox(ctx, "owner", agents[0].ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ConversationID == g.MainConversationID || item.ConversationID == thread.ID {
			t.Fatal("revoked group remained in Agent inbox")
		}
	}
}
func TestGroupContextUsesBoundedUnreadWindowAndAcknowledgedProjection(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	for i := 0; i < 30; i++ {
		groupSend(t, s, g.MainConversationID, fmt.Sprint(i), fmt.Sprintf("Ambient %d", i), agents[1].ID)
	}
	target := groupSend(t, s, g.MainConversationID, "direct", "REQUIRED_CURRENT", agents[0].ID)[0]
	r, err := s.ClaimAvailable(ctx, ClaimLimits{Agents: []string{agents[1].ID}})
	if err != nil || r.ID != target.ID {
		t.Fatalf("claim wrong session: %+v %v", r, err)
	}
	in, err := s.Input(ctx, r)
	if err != nil || len(in.History) != 8 || in.HistoryCount != 30 {
		t.Fatalf("full group history injected: %d/%d %v", len(in.History), in.HistoryCount, err)
	}
	batch := []runtime.Message{}
	for i := len(in.History) - 1; i >= 0; i-- {
		m := in.History[i]
		batch = append(batch, runtime.Message{SourceID: m.ID, Role: m.Role, Content: m.Content})
	}
	batch = append(batch, runtime.Message{SourceID: in.Current.ID, Role: "user", Content: in.Current.Content})
	if err = s.PrepareContext(ctx, r, 2000, 22, batch...); err != nil {
		t.Fatal(err)
	}
	if err = s.Finish(ctx, r, runtime.Result{Text: "Visible reply", Usage: runtime.Usage{Source: "mock"}}, 2000); err != nil {
		t.Fatal(err)
	}
	inbox, err := s.Inbox(ctx, "owner", agents[0].ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	unread := 0
	for _, item := range inbox {
		if item.State == "unread" {
			unread++
		}
	}
	if unread != 22 {
		t.Fatalf("skipped messages silently acknowledged: %d", unread)
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM runs WHERE group_id=?", g.ID).Scan(&count); err != nil || count != 31 {
		t.Fatalf("reply triggered self or peers: %d %v", count, err)
	}
	next := groupSend(t, s, g.MainConversationID, "next", "NEXT", agents[0].ID)[0]
	next, err = s.ClaimAvailable(ctx, ClaimLimits{Agents: []string{agents[1].ID}})
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Input(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, m := range again.History {
		if seen[m.ID] {
			t.Fatal("duplicate context item")
		}
		seen[m.ID] = true
	}
	if !seen[in.Current.ID] {
		t.Fatal("committed Session history lost")
	}
	peer := groupSend(t, s, g.MainConversationID, "peer", "PEER", agents[2].ID)[0]
	peer.ContextUpperSeq = 1000
	peerInput, err := s.Input(ctx, peer)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range peerInput.History {
		if strings.Contains(m.Content, "Visible reply") {
			found = true
			if m.Role != "user" || !strings.Contains(m.Content, agents[0].ID) {
				t.Fatal("peer output impersonated own assistant")
			}
		}
	}
	if !found {
		t.Fatal("visible peer output unavailable")
	}
}

func TestNewMemberReceivesBoundedExistingConversationWithoutWaking(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		groupSend(t, s, g.MainConversationID, fmt.Sprint(i), fmt.Sprintf("Existing %d", i), agents[0].ID)
	}
	newcomer, err := s.CreateAgent(ctx, "owner", "New member", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, newcomer.ID, true); err != nil {
		t.Fatal(err)
	}
	current := groupSend(t, s, g.MainConversationID, "welcome", "Current instruction", newcomer.ID)[0]
	input, err := s.Input(ctx, current)
	if err != nil {
		t.Fatal(err)
	}
	if len(input.History) != 7 || !strings.Contains(input.History[0].Content, "Existing 19") {
		t.Fatalf("new member context: %+v", input.History)
	}
	var runs int
	if err = s.db.QueryRow("SELECT count(*) FROM runs WHERE agent_id=?", newcomer.ID).Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("history replay created work: %d %v", runs, err)
	}
}
