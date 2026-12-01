package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"groupbot/internal/runtime"
)

func callTool(s *Store, r Run, call, name string, args any) runtime.ToolResult {
	raw, _ := json.Marshal(args)
	return s.ExecuteTool(context.Background(), r.ID, runtime.ToolCall{CallID: call, Name: name, Arguments: raw})
}
func claimed(t *testing.T, s *Store) Run {
	t.Helper()
	r, err := s.Claim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func object(t *testing.T, result runtime.ToolResult) map[string]any {
	t.Helper()
	if result.Error != "" {
		t.Fatalf("tool failed: %+v", result)
	}
	var out map[string]any
	if err := json.Unmarshal(result.Output, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func handoffArgs(target, key string) map[string]any {
	return map[string]any{"agent_id": target, "content": "Please review the result", "key": key}
}
func TestToolsBindIdentityScopeSnapshotAndBoundedOriginals(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	private, err := s.CreateConversation(ctx, "owner", agents[0].ID, "private")
	if err != nil {
		t.Fatal(err)
	}
	privateRuns := groupSend(t, s, private.ID, "private", "private canary")
	if _, err = s.Cancel(ctx, "owner", privateRuns[0].ID); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("界🙂", 900)
	roots := groupSend(t, s, g.MainConversationID, "root", text)
	future := groupSend(t, s, g.MainConversationID, "later", "future canary")
	r := claimed(t, s)
	if r.ID != roots[0].ID {
		t.Fatal("wrong claim")
	}
	for key, args := range map[string]any{"forged": map[string]any{"owner_id": "other"}, "scope": map[string]any{"group_id": g.ID}} {
		if got := callTool(s, r, key, "get_group_state", args); got.Error != "invalid_tool_arguments" {
			t.Fatalf("override accepted: %+v", got)
		}
	}
	first := object(t, callTool(s, r, "state1", "get_group_state", map[string]any{}))
	second := object(t, callTool(s, r, "state2", "get_group_state", map[string]any{}))
	if first["state_version"] != second["state_version"] {
		t.Fatal("reading state changed state version")
	}
	for _, foreign := range []string{privateRuns[0].MessageID, future[0].MessageID} {
		if got := callTool(s, r, foreign, "read_message", map[string]any{"message_id": foreign}); got.Error != "message_not_found" {
			t.Fatalf("unavailable message leaked: %+v", got)
		}
	}
	search := object(t, callTool(s, r, "search", "search_messages", map[string]any{}))
	items := search["items"].([]any)
	if len(items) != 1 || !items[0].(map[string]any)["truncated"].(bool) {
		t.Fatalf("snapshot/preview wrong: %+v", search)
	}
	var restored strings.Builder
	offset := 0
	for i := 0; i < 2; i++ {
		out := object(t, callTool(s, r, string(rune('a'+i)), "read_message", map[string]any{"message_id": r.MessageID, "offset": offset}))
		restored.WriteString(out["content"].(string))
		offset = int(out["next_offset"].(float64))
		if out["complete"].(bool) != (i == 1) {
			t.Fatal("wrong continuation")
		}
	}
	if restored.String() != text {
		t.Fatal("paged Unicode original corrupted")
	}
	if _, err = s.ToolAudit(ctx, "other", r.ID, 0, 100); err != ErrNotFound {
		t.Fatal("foreign audit visible")
	}
	audit, err := s.ToolAudit(ctx, "owner", r.ID, 0, 100)
	if err != nil || len(audit) != 9 {
		t.Fatalf("audit missing %d %v", len(audit), err)
	}
	if _, err = s.Cancel(ctx, "owner", r.ID); err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, r, "state1", "get_group_state", map[string]any{}); got.Error != "tool_denied" {
		t.Fatalf("cancelled run replayed authorized cache: %+v", got)
	}
}
func TestHandoffConcurrentReplayCancellationAndRecovery(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	groupSend(t, s, g.MainConversationID, "root", "Root task")
	r := claimed(t, s)
	args := handoffArgs(agents[1].ID, "review")
	var wg sync.WaitGroup
	results := make(chan runtime.ToolResult, 16)
	for range 16 {
		wg.Go(func() { results <- callTool(s, r, "same-call", "send_message", args) })
	}
	wg.Wait()
	close(results)
	targetRun := ""
	replays := 0
	for got := range results {
		out := object(t, got)
		if targetRun == "" {
			targetRun = out["run_id"].(string)
		}
		if targetRun != out["run_id"] {
			t.Fatal("duplicate child")
		}
		if got.Replayed {
			replays++
		}
	}
	if replays != 15 {
		t.Fatalf("replays %d", replays)
	}
	msgs, err := s.Messages(ctx, "owner", g.MainConversationID, 0, 100)
	if err != nil || len(msgs) != 2 || msgs[1].AuthorAgentID != r.AgentID || msgs[1].SourceRunID != r.ID {
		t.Fatalf("bad delivery %+v %v", msgs, err)
	}
	if got := callTool(s, r, "same-call", "send_message", handoffArgs(agents[2].ID, "review")); got.Error != "tool_call_conflict" {
		t.Fatal("call changed intent")
	}
	if err = s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, r, "same-call", "send_message", args); got.Error != "tool_denied" {
		t.Fatal("interrupted run reused tool authority")
	}
	child := claimed(t, s)
	if child.ID != targetRun || child.RootMessageID != r.MessageID || child.ParentRunID != r.ID || child.HandoffDepth != 1 {
		t.Fatalf("lost causal identity: %+v", child)
	}
	input, err := s.Input(ctx, child)
	if err != nil || input.Current.Role != "user" || !strings.Contains(input.Current.Content, r.AgentID) {
		t.Fatalf("peer impersonated user or own assistant: %+v %v", input, err)
	}
	if _, err = s.Cancel(ctx, "owner", r.ID); err != nil {
		t.Fatal(err)
	}
	current, err := s.Run(ctx, "owner", child.ID)
	if err != nil || current.Status != "running" {
		t.Fatal("parent cancellation silently revoked delivered work")
	}
}
func TestHandoffSemanticDeduplicationLoopAndDepthBudgets(t *testing.T) {
	s, g, a := groupFixture(t)
	ctx := context.Background()
	groupSend(t, s, g.MainConversationID, "root", "Root")
	r := claimed(t, s)
	args := handoffArgs(a[1].ID, "one")
	first := object(t, callTool(s, r, "first", "send_message", args))
	again := object(t, callTool(s, r, "retry", "send_message", args))
	if first["run_id"] != again["run_id"] {
		t.Fatal("intent repeated")
	}
	if got := callTool(s, r, "changed", "send_message", handoffArgs(a[2].ID, "one")); got.Error != "handoff_conflict" {
		t.Fatal("intent altered")
	}
	if got := callTool(s, r, "cycle", "send_message", handoffArgs(a[1].ID, "two")); got.Error != "handoff_cycle_limit" {
		t.Fatalf("duplicate edge allowed: %+v", got)
	}
	if got := callTool(s, r, "self", "send_message", handoffArgs(a[0].ID, "self")); got.Error != "handoff_denied" {
		t.Fatal("self wake allowed")
	}
	other, err := s.CreateAgent(ctx, "owner", "outsider", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, r, "outsider", "send_message", handoffArgs(other.ID, "other")); got.Error != "handoff_denied" {
		t.Fatal("nonmember called")
	}
	for i := 2; i <= 3; i++ {
		r = claimed(t, s)
		object(t, callTool(s, r, "next", "send_message", handoffArgs(a[i].ID, "next")))
	}
	r = claimed(t, s)
	if r.HandoffDepth != 3 {
		t.Fatal("depth not persisted")
	}
	if got := callTool(s, r, "excess", "send_message", handoffArgs(a[4].ID, "next")); got.Error != "handoff_depth_limit" {
		t.Fatalf("unbounded chain: %+v", got)
	}
}
func TestHandoffRootFanoutBudgetAndAtomicRollback(t *testing.T) {
	s, g, a := groupFixture(t)
	groupSend(t, s, g.MainConversationID, "root", "Root")
	r := claimed(t, s)
	if _, err := s.db.Exec("CREATE TRIGGER fail_handoff BEFORE INSERT ON handoffs BEGIN SELECT RAISE(ABORT,'injected failure'); END"); err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, r, "fault", "send_message", handoffArgs(a[1].ID, "fault")); got.Error != "tool_storage_error" {
		t.Fatalf("expected failure %+v", got)
	}
	for table, want := range map[string]int{"messages": 1, "runs": 1, "handoffs": 0, "tool_audit": 1} {
		var n int
		if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != want {
			t.Fatalf("partial %s: %d %v", table, n, err)
		}
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_handoff"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < 5; i++ {
		object(t, callTool(s, r, a[i].ID, "send_message", handoffArgs(a[i].ID, a[i].ID)))
	}
	b := claimed(t, s)
	for i := 0; i < 5; i++ {
		if i != 1 {
			object(t, callTool(s, b, a[i].ID, "send_message", handoffArgs(a[i].ID, a[i].ID)))
		}
	}
	c := claimed(t, s)
	if got := callTool(s, c, "excess", "send_message", handoffArgs(a[0].ID, "excess")); got.Error != "handoff_chain_limit" {
		t.Fatalf("unbounded fanout: %+v", got)
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM handoffs").Scan(&n); err != nil || n != 8 {
		t.Fatalf("wrong fanout %d %v", n, err)
	}
}

func TestCreateTaskToolRequiresActiveGoalAndIsIdempotent(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	mission, err := s.CreateMission(ctx, "owner", g.ID, MissionSpec{Title: "Task decomposition mission"})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{MissionID: mission.ID, Title: "agent-authored work", Objective: "permit bounded task decomposition", AcceptanceCriteria: []string{"reviewable task evidence"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	r := groupSend(t, s, g.MainConversationID, "create-task-tool", "Decompose the active goal", agents[0].ID)[0]
	r = claimed(t, s)
	args := map[string]any{"goal_id": goal.ID, "title": "Add focused regression", "work_type": "test", "target": "scheduler", "target_version": "current", "lane": "execute"}
	missionStatus := "paused"
	mission, err = s.UpdateMission(ctx, "owner", g.ID, MissionPatch{ExpectedRevision: mission.Revision, Status: &missionStatus})
	if err != nil {
		t.Fatal(err)
	}
	if result := callTool(s, r, "create-task-mission-paused", "create_task", args); result.Error != "task_creation_denied" {
		t.Fatalf("paused Mission accepted agent-created task: %+v", result)
	}
	missionStatus = "active"
	mission, err = s.UpdateMission(ctx, "owner", g.ID, MissionPatch{ExpectedRevision: mission.Revision, Status: &missionStatus})
	if err != nil {
		t.Fatal(err)
	}
	created := object(t, callTool(s, r, "create-task-call", "create_task", args))
	taskID, ok := created["id"].(string)
	if !ok || taskID == "" {
		t.Fatalf("task response lacks id: %+v", created)
	}
	task, err := s.Task(ctx, "owner", taskID)
	if err != nil || task.GroupID != g.ID || task.GoalID != goal.ID || task.CreatedByRunID != r.ID || task.Status != "pending" {
		t.Fatalf("created task not bound to active Run/Goal: %+v %v", task, err)
	}
	replayed := callTool(s, r, "create-task-call", "create_task", args)
	if replayed.Error != "" || !replayed.Replayed {
		t.Fatalf("same tool call not idempotent: %+v", replayed)
	}
	replayedObject := object(t, replayed)
	if replayedObject["id"] != taskID {
		t.Fatalf("replay created a different task: %+v", replayedObject)
	}
	if result := callTool(s, r, "different-call-same-work", "create_task", args); result.Error != "task_creation_conflict" {
		t.Fatalf("duplicate work fingerprint accepted under a new call ID: %+v", result)
	}
	withUnknown := map[string]any{"goal_id": goal.ID, "title": "Injected identity", "work_type": "test", "target": "scheduler", "target_version": "current", "lane": "execute", "owner_id": "attacker"}
	if result := callTool(s, r, "unknown-field", "create_task", withUnknown); result.Error != "invalid_tool_arguments" {
		t.Fatalf("unknown identity argument accepted: %+v", result)
	}
	changed := map[string]any{"goal_id": goal.ID, "title": "Different task", "work_type": "test", "target": "scheduler", "target_version": "current", "lane": "execute"}
	if result := callTool(s, r, "create-task-call", "create_task", changed); result.Error != "tool_call_conflict" {
		t.Fatalf("call ID intent changed: %+v", result)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "pause", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if result := callTool(s, r, "create-task-while-paused", "create_task", changed); result.Error != "task_creation_denied" {
		t.Fatalf("paused Goal accepted agent-created task: %+v", result)
	}
	items, err := s.Tasks(ctx, "owner", g.ID, 0, 20)
	if err != nil || len(items) != 1 {
		t.Fatalf("failed attempt left task side effect: %+v %v", items, err)
	}
}

func TestConcurrentAgentsCannotCreateDuplicateGoalTask(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "concurrent decomposition", Objective: "deduplicate shared work under a Goal", AcceptanceCriteria: []string{"only one task row"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	runs := groupSend(t, s, g.MainConversationID, "concurrent-create-task", "Create a task", agents[0].ID, agents[1].ID)
	if len(runs) != 2 {
		t.Fatalf("expected two authorized member runs, got %d", len(runs))
	}
	claimedRuns := []Run{claimed(t, s), claimed(t, s)}
	args := map[string]any{"goal_id": goal.ID, "title": "Shared focused test", "work_type": "test", "target": "scheduler", "target_version": "current", "lane": "execute"}
	results := make(chan runtime.ToolResult, 2)
	var wg sync.WaitGroup
	for i, run := range claimedRuns {
		wg.Add(1)
		go func(i int, run Run) {
			defer wg.Done()
			results <- callTool(s, run, fmt.Sprintf("create-task-%d", i), "create_task", args)
		}(i, run)
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for result := range results {
		if result.Error == "" {
			success++
		} else if result.Error == "task_creation_conflict" {
			conflict++
		} else {
			t.Fatalf("unexpected concurrent task result: %+v", result)
		}
	}
	items, err := s.Tasks(ctx, "owner", g.ID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if success != 1 || conflict != 1 || len(items) != 1 || items[0].GoalID != goal.ID {
		t.Fatalf("task dedupe failed: success=%d conflict=%d tasks=%+v", success, conflict, items)
	}
}
