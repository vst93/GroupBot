package storage

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"groupbot/internal/runtime"
)

func createMemory(t *testing.T, s *Store, spec MemorySpec) Memory {
	t.Helper()
	m, err := s.CreateMemory(context.Background(), "owner", spec)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func memoryIDs(items []Memory) map[string]bool {
	out := map[string]bool{}
	for _, item := range items {
		out[item.ID] = true
	}
	return out
}
func TestFiveMemoryScopesAuthorizeContextWithoutCrossScopeLeakage(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	groupSend(t, s, g.MainConversationID, "both", "group turn", agents[0].ID, agents[1].ID)
	first := claimed(t, s)
	second := claimed(t, s)
	if first.AgentID == second.AgentID {
		t.Fatal("expected independent agents")
	}
	primary := first
	peer := second
	global := createMemory(t, s, MemorySpec{ScopeType: "global", Kind: "procedure", Content: "GLOBAL_CANARY", Status: "active", Sensitivity: "normal"})
	portable := createMemory(t, s, MemorySpec{ScopeType: "agent", AgentID: primary.AgentID, Kind: "experience", Content: "AGENT_CANARY", Status: "active", Sensitivity: "normal"})
	group := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "decision", Content: "GROUP_CANARY", Status: "active", Sensitivity: "normal"})
	member := createMemory(t, s, MemorySpec{ScopeType: "membership", AgentID: primary.AgentID, GroupID: g.ID, Kind: "preference", Content: "MEMBERSHIP_CANARY", Status: "active", Sensitivity: "normal"})
	session := createMemory(t, s, MemorySpec{ScopeType: "session", SessionID: primary.SessionID, Kind: "observation", Content: "SESSION_CANARY", Status: "active", Sensitivity: "normal"})
	sensitive := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "observation", Content: "SENSITIVE_CANARY", Status: "active", Sensitivity: "sensitive"})
	restricted := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "fact", Content: "RESTRICTED_CANARY", Status: "active", Sensitivity: "restricted"})
	input, err := s.Input(ctx, primary)
	if err != nil {
		t.Fatal(err)
	}
	ids := memoryIDs(input.Memories)
	for _, m := range []Memory{global, portable, group, member, session} {
		if !ids[m.ID] {
			t.Fatalf("authorized scope missing %s", m.ScopeType)
		}
	}
	for _, m := range []Memory{sensitive, restricted} {
		if ids[m.ID] {
			t.Fatalf("noninjectable memory leaked: %s", m.Content)
		}
	}
	peerInput, err := s.Input(ctx, peer)
	if err != nil {
		t.Fatal(err)
	}
	peerIDs := memoryIDs(peerInput.Memories)
	if !peerIDs[global.ID] || !peerIDs[group.ID] || peerIDs[portable.ID] || peerIDs[member.ID] || peerIDs[session.ID] {
		t.Fatalf("peer scope leak: %+v", peerIDs)
	}
	private, err := s.CreateConversation(ctx, "owner", primary.AgentID, "private")
	if err != nil {
		t.Fatal(err)
	}
	privateRun := groupSend(t, s, private.ID, "private", "private turn")[0]
	privateRun, err = s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	privateInput, err := s.Input(ctx, privateRun)
	if err != nil {
		t.Fatal(err)
	}
	privateIDs := memoryIDs(privateInput.Memories)
	if !privateIDs[global.ID] || !privateIDs[portable.ID] || privateIDs[group.ID] || privateIDs[member.ID] || privateIDs[session.ID] {
		t.Fatalf("private scope leak: %+v", privateIDs)
	}
	other, err := s.CreateGroup(ctx, "owner", "Other", []string{primary.AgentID})
	if err != nil {
		t.Fatal(err)
	}
	otherRun := groupSend(t, s, other.MainConversationID, "other", "other group")[0]
	otherRun, err = s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	otherInput, err := s.Input(ctx, otherRun)
	if err != nil {
		t.Fatal(err)
	}
	otherIDs := memoryIDs(otherInput.Memories)
	if !otherIDs[global.ID] || !otherIDs[portable.ID] || otherIDs[group.ID] || otherIDs[member.ID] || otherIDs[session.ID] {
		t.Fatalf("cross-group leak: %+v", otherIDs)
	}
}
func TestConcurrentMemoryRevisionHasOneWinnerAndAuditedHistory(t *testing.T) {
	s, _, agents := groupFixture(t)
	ctx := context.Background()
	m := createMemory(t, s, MemorySpec{ScopeType: "agent", AgentID: agents[0].ID, Kind: "fact", Content: "initial", Status: "active", Sensitivity: "normal"})
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 16; i++ {
		wg.Go(func() {
			content := "revision"
			_, err := s.UpdateMemory(ctx, "owner", m.ID, MemoryPatch{ExpectedRevision: 1, Content: &content})
			if err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			} else if !errors.Is(err, ErrConflict) {
				t.Errorf("unexpected update: %v", err)
			}
		})
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("lost optimistic concurrency: winners=%d", success)
	}
	current, err := s.Memory(ctx, "owner", m.ID)
	if err != nil || current.Revision != 2 || current.Content != "revision" {
		t.Fatalf("bad revision: %+v %v", current, err)
	}
	audit, err := s.MemoryAudit(ctx, "owner", m.ID, 0, 100)
	if err != nil || len(audit) != 2 || audit[0].Action != "created" || audit[1].FromRevision == nil || *audit[1].FromRevision != 1 {
		t.Fatalf("bad audit: %+v %v", audit, err)
	}
	if err = s.DeleteMemory(ctx, "owner", m.ID, 1); !errors.Is(err, ErrConflict) {
		t.Fatal("stale delete succeeded")
	}
	if err = s.DeleteMemory(ctx, "other", m.ID, 2); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign delete exposed memory")
	}
}
func TestAgentMemoryProposalSearchRevisionOriginAndRevocation(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	runs := groupSend(t, s, g.MainConversationID, "source", "记住中文项目约定", agents[0].ID, agents[1].ID)
	first := claimed(t, s)
	second := claimed(t, s)
	var mine, peer Run
	if first.AgentID == agents[0].ID {
		mine, peer = first, second
	} else {
		mine, peer = second, first
	}
	source := "message:" + mine.MessageID
	proposal := object(t, callTool(s, mine, "propose", "memory_propose", map[string]any{"scope": "membership", "kind": "decision", "content": "中文项目必须保留审计来源", "source_refs": []string{source}, "tags": []string{"审计"}}))
	memoryID := proposal["id"].(string)
	if proposal["status"] != "candidate" {
		t.Fatal("agent memory bypassed candidate governance")
	}
	found := object(t, callTool(s, mine, "search", "memory_search", map[string]any{"query": "项目必须保留"}))
	if len(found["items"].([]any)) != 1 {
		t.Fatalf("Chinese FTS missed: %+v", found)
	}
	if got := callTool(s, peer, "read-foreign", "memory_read", map[string]any{"memory_id": memoryID}); got.Error != "memory_not_found" {
		t.Fatalf("membership candidate leaked: %+v", got)
	}
	revised := object(t, callTool(s, mine, "revise", "memory_revise", map[string]any{"memory_id": memoryID, "expected_revision": 1, "content": "中文项目必须保留可追溯审计来源", "source_refs": []string{source}, "tags": []string{"审计", "来源"}}))
	if revised["revision"].(float64) != 2 {
		t.Fatal("revision not advanced")
	}
	if got := callTool(s, mine, "stale", "memory_revise", map[string]any{"memory_id": memoryID, "expected_revision": 1, "content": "stale", "source_refs": []string{source}}); got.Error != "memory_revision_conflict" {
		t.Fatalf("stale tool overwrite: %+v", got)
	}
	status := "active"
	activated, err := s.UpdateMemory(ctx, "owner", memoryID, MemoryPatch{ExpectedRevision: 2, Status: &status})
	if err != nil || activated.Revision != 3 {
		t.Fatalf("activation failed: %+v %v", activated, err)
	}
	agentProposal := object(t, callTool(s, mine, "agent-proposal", "memory_propose", map[string]any{"scope": "agent", "kind": "experience", "content": "GROUP_ORIGIN_SECRET", "source_refs": []string{source}}))
	agentID := agentProposal["id"].(string)
	agentActive, err := s.UpdateMemory(ctx, "owner", agentID, MemoryPatch{ExpectedRevision: 1, Status: &status})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateGroup(ctx, "owner", "Other", []string{mine.AgentID})
	if err != nil {
		t.Fatal(err)
	}
	otherRun := groupSend(t, s, other.MainConversationID, "other", "other")[0]
	otherRun, err = s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, otherRun, "origin-read", "memory_read", map[string]any{"memory_id": agentActive.ID}); got.Error != "memory_not_found" {
		t.Fatalf("origin-bound agent memory crossed group: %+v", got)
	}
	if _, err = s.Cancel(ctx, "owner", mine.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, mine.AgentID, false); err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, mine, "after-leave", "memory_read", map[string]any{"memory_id": memoryID}); got.Error != "tool_denied" {
		t.Fatalf("revoked run retained memory: %+v", got)
	}
	_ = runs
}
func TestMemorySourcesDeleteAndMarkdownExportStayScoped(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	base := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "fact", Content: "# heading\n<script>bad()</script>", Status: "active", Sensitivity: "normal", Tags: []string{"safe"}})
	derived := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "procedure", Content: "derived", Status: "candidate", Sensitivity: "normal", SourceRefs: []string{"memory:" + base.ID}, SupersedesID: base.ID})
	if err := s.DeleteMemory(ctx, "owner", base.ID, 1); !errors.Is(err, ErrConflict) {
		t.Fatal("deleted referenced source")
	}
	other, err := s.CreateGroup(ctx, "owner", "Other", []string{agents[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	foreign := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: other.ID, Kind: "fact", Content: "FOREIGN_SECRET", Status: "active", Sensitivity: "normal"})
	exported, err := s.ExportMemories(ctx, "owner", "group", "", g.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exported, "> # heading") || !strings.Contains(exported, "> &lt;script&gt;bad()&lt;/script&gt;") || strings.Contains(exported, foreign.Content) {
		t.Fatalf("unsafe or leaking export:\n%s", exported)
	}
	if err = s.DeleteMemory(ctx, "owner", derived.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteMemory(ctx, "owner", base.ID, 1); err != nil {
		t.Fatal(err)
	}
}
func TestMemoryContextBatchPinsRevision(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	run := groupSend(t, s, g.MainConversationID, "run", "current", agents[0].ID)[0]
	run = claimed(t, s)
	m := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "fact", Content: "PINNED", Status: "active", Sensitivity: "normal"})
	input, err := s.Input(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(input.Memories) != 1 || input.Memories[0].ID != m.ID {
		t.Fatal("memory not loaded")
	}
	content := "changed"
	if _, err = s.UpdateMemory(ctx, "owner", m.ID, MemoryPatch{ExpectedRevision: 1, Content: &content}); err != nil {
		t.Fatal(err)
	}
	if err = s.PrepareContextWithMemories(ctx, run, 100, 0, 0, input.Memories); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale memory batch committed: %v", err)
	}
	input, err = s.Input(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	current := runtime.Message{Role: input.Current.Role, Content: input.Current.Content, SourceID: input.Current.ID}
	if err = s.PrepareContextWithMemories(ctx, run, 100, 0, 0, input.Memories, current); err != nil {
		t.Fatal(err)
	}
	archived := "archived"
	if _, err = s.UpdateMemory(ctx, "owner", m.ID, MemoryPatch{ExpectedRevision: 2, Status: &archived}); !errors.Is(err, ErrConflict) {
		t.Fatalf("active run allowed memory revocation with transmitted context: %v", err)
	}
	if err = s.Fail(ctx, run, "test_complete"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateMemory(ctx, "owner", m.ID, MemoryPatch{ExpectedRevision: 2, Status: &archived}); err != nil {
		t.Fatal(err)
	}
}

func TestNormalMemoryRejectsCredentialShapedContentAcrossGovernanceEntrypoints(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	g, err := s.CreateNativeGroup(ctx, "owner", "Memory governance", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{
		"api_key=secret-value",
		"Authorization: Bearer abcdefghijklmnop",
		"-----BEGIN PRIVATE KEY-----",
		"AWS access_key=secret-value",
		"github token ghp_fixture12345678901234567890",
	} {
		_, err = s.CreateMemory(ctx, "owner", MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "experience", Content: content, Status: "candidate", Sensitivity: "normal"})
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("credential-shaped normal memory accepted: %q: %v", content, err)
		}
	}
	allowed, err := s.CreateMemory(ctx, "owner", MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "experience", Content: "api_key=secret-value", Status: "candidate", Sensitivity: "sensitive"})
	if err != nil {
		t.Fatalf("explicit sensitive memory rejected: %v", err)
	}
	if _, err = s.ReviewMemoryBatch(ctx, "owner", []MemoryBatchDecision{{MemoryID: allowed.ID, ExpectedRevision: allowed.Revision, Decision: "promote"}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("sensitive memory promoted: %v", err)
	}
	plain := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "experience", Content: "bounded experience", Status: "candidate", Sensitivity: "normal"})
	if _, err = s.UpdateMemory(ctx, "owner", plain.ID, MemoryPatch{ExpectedRevision: plain.Revision, Content: func() *string { value := "password=secret-value"; return &value }()}); !errors.Is(err, ErrConflict) {
		t.Fatal("credential-shaped content entered through revision")
	}
	if _, err = s.CreateMemory(ctx, "owner", MemorySpec{ScopeType: "membership", AgentID: agent.ID, GroupID: g.ID, Kind: "experience", Content: "safe scoped experience", Status: "candidate", Sensitivity: "normal"}); err != nil {
		t.Fatalf("safe normal memory rejected: %v", err)
	}
}

func TestAgentMemoryToolsRejectSensitiveContentAndRespectRevocation(t *testing.T) {
	s, group, agents := groupFixture(t)
	ctx := context.Background()
	agent := agents[0]
	message, _, _, err := s.SendMessage(ctx, "owner", group.MainConversationID, "memory-tools", "Review the scoped memory", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	run := claimed(t, s)
	source := "message:" + message.ID
	secret := callTool(s, run, "propose-secret", "memory_propose", map[string]any{
		"scope": "group", "kind": "experience", "content": "password=secret-value", "source_refs": []string{source},
	})
	if secret.Error != "memory_sensitive_content" {
		t.Fatalf("memory_propose sensitive result: %+v", secret)
	}
	candidate := object(t, callTool(s, run, "propose-safe", "memory_propose", map[string]any{
		"scope": "membership", "kind": "experience", "content": "scoped review evidence", "source_refs": []string{source},
	}))
	memoryID := candidate["id"].(string)
	revised := callTool(s, run, "revise-secret", "memory_revise", map[string]any{
		"memory_id": memoryID, "expected_revision": 1, "content": "Authorization: Bearer abcdefghijklmnop", "source_refs": []string{source},
	})
	if revised.Error != "memory_sensitive_content" {
		t.Fatalf("memory_revise sensitive result: %+v", revised)
	}
	if err = s.SetMember(ctx, "owner", group.ID, agent.ID, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("busy member revocation result: %v", err)
	}
	if err = s.Fail(ctx, run, "test_complete"); err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", group.ID, agent.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, run, "search-after-revoke", "memory_search", map[string]any{"query": "scoped review evidence"}); got.Error != "tool_denied" {
		t.Fatalf("revoked run searched memory: %+v", got)
	}
}

func TestLiveMemoryDeduplicationIsScopeAndOriginAware(t *testing.T) {
	s, g, agents := groupFixture(t)
	spec := MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "fact", Content: "same", Status: "active", Sensitivity: "normal"}
	createMemory(t, s, spec)
	if _, err := s.CreateMemory(context.Background(), "owner", spec); !errors.Is(err, ErrConflict) {
		t.Fatalf("exact live duplicate accepted: %v", err)
	}
	if _, err := s.CreateMemory(context.Background(), "owner", MemorySpec{ScopeType: "agent", AgentID: agents[0].ID, Kind: "fact", Content: "same", Status: "active", Sensitivity: "normal"}); err != nil {
		t.Fatalf("different scope incorrectly deduplicated: %v", err)
	}
}
