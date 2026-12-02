package api

import (
	"context"
	"testing"
	"time"

	"groupbot/internal/runtime"
)

func TestMissionGoalDriveHTTPOwnerRevisionAndLifecycle(t *testing.T) {
	f := setup(t, runtime.Mock{})
	agent, conversation := f.conversation(t)
	status, body := f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "自治测试组", "member_ids": []string{agent.ID}}, "")
	if status != 201 {
		t.Fatalf("create group: %d %s", status, body)
	}
	group := decodeInto[struct {
		ID   string `json:"id"`
		Main string `json:"main_conversation_id"`
	}](t, body)
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/mission", map[string]any{"title": "可靠交付", "description": "用户定义的长期方向"}, "")
	if status != 201 {
		t.Fatalf("create mission: %d %s", status, body)
	}
	mission := decodeInto[struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}](t, body)
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/goals", map[string]any{"mission_id": mission.ID, "title": "可恢复会话", "objective": "验证恢复路径", "acceptance_criteria": []string{"恢复后读取历史", "停止后不重复副作用"}}, "")
	if status != 201 {
		t.Fatalf("create goal: %d %s", status, body)
	}
	goal := decodeInto[struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
		Status   string `json:"status"`
	}](t, body)
	if goal.Status != "draft" || goal.Revision != 1 {
		t.Fatalf("goal defaults: %+v", goal)
	}
	status, body = f.request(t, "PATCH", "/api/v1/goals/"+goal.ID, map[string]any{"expected_revision": 1, "objective": "由实际持久化流程验证"}, "")
	if status != 200 {
		t.Fatalf("update goal: %d %s", status, body)
	}
	updated := decodeInto[struct {
		Revision int64 `json:"revision"`
	}](t, body)
	if updated.Revision != 2 {
		t.Fatalf("revision: %+v", updated)
	}
	status, body = f.request(t, "PATCH", "/api/v1/goals/"+goal.ID, map[string]any{"expected_revision": 1, "title": "陈旧写入"}, "")
	if status != 409 {
		t.Fatalf("stale update accepted: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/goals/"+goal.ID+"/transition", map[string]any{"action": "start", "expected_revision": updated.Revision}, "")
	if status != 200 {
		t.Fatalf("start goal: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/goals/"+goal.ID+"/budget", nil, "")
	if status != 200 {
		t.Fatalf("read unconfigured goal budget: %d %s", status, body)
	}
	unconfiguredBudget := decodeInto[struct {
		DailyRunLimit *int `json:"daily_run_limit"`
	}](t, body)
	if unconfiguredBudget.DailyRunLimit != nil {
		t.Fatalf("budget default is not unlimited: %+v", unconfiguredBudget)
	}
	status, body = f.request(t, "PATCH", "/api/v1/goals/"+goal.ID+"/budget", map[string]any{"expected_revision": 0, "daily_run_limit": 2}, "")
	if status != 409 {
		t.Fatalf("unqualified budget schema was silently enabled: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/goals/"+goal.ID+"/loop", nil, "")
	if status != 200 {
		t.Fatalf("read default loop policy: %d %s", status, body)
	}
	defaultLoop := decodeInto[struct {
		FailureLimit int `json:"failure_limit"`
	}](t, body)
	if defaultLoop.FailureLimit != 0 {
		t.Fatalf("loop supervision unexpectedly enabled by default: %+v", defaultLoop)
	}
	status, body = f.request(t, "PATCH", "/api/v1/goals/"+goal.ID+"/loop", map[string]any{"expected_revision": 0, "failure_limit": 3, "base_backoff_seconds": 5, "max_backoff_seconds": 60}, "")
	if status != 409 {
		t.Fatalf("unqualified loop migration was silently enabled: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/goals/"+goal.ID+"/transition", map[string]any{"action": "pause", "expected_revision": updated.Revision + 1}, "")
	if status != 200 {
		t.Fatalf("pause goal: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/goals/"+goal.ID+"/transition", map[string]any{"action": "resume", "expected_revision": updated.Revision + 2}, "")
	if status != 200 {
		t.Fatalf("resume goal: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+group.ID+"/goals", nil, "")
	if status != 200 {
		t.Fatalf("list goals: %d %s", status, body)
	}
	status, body = f.request(t, "PATCH", "/api/v1/agents/"+agent.ID+"/drive", map[string]any{"expected_revision": 0, "initiative_level": 2, "focus": "Review reliability", "enabled": true}, "")
	if status != 200 {
		t.Fatalf("set drive: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/agents/"+agent.ID+"/drive", nil, "")
	if status != 200 {
		t.Fatalf("read drive: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+group.ID+"/mission", nil, "")
	if status != 200 {
		t.Fatalf("read mission: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/jobs", map[string]any{"goal_id": goal.ID, "agent_id": agent.ID, "event_key": "api-goal-wakeup", "payload": map[string]string{"request": "perform acceptance checks"}}, "")
	if status != 201 {
		t.Fatalf("queue scheduler job: %d %s", status, body)
	}
	queuedJob := decodeInto[struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}](t, body)
	if queuedJob.Status != "queued" {
		t.Fatalf("job status: %+v", queuedJob)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status, body = f.request(t, "GET", "/api/v1/jobs/"+queuedJob.ID, nil, "")
		if status == 200 {
			current := decodeInto[struct {
				Status string `json:"status"`
				RunID  string `json:"run_id"`
			}](t, body)
			if current.Status == "completed" {
				if current.RunID == "" {
					t.Fatal("job completed without run reference")
				}
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	status, body = f.request(t, "GET", "/api/v1/jobs/"+queuedJob.ID, nil, "")
	jobResult := decodeInto[struct {
		Status string `json:"status"`
		RunID  string `json:"run_id"`
	}](t, body)
	if status != 200 || jobResult.Status != "completed" || jobResult.RunID == "" {
		t.Fatalf("job did not complete against run: %d %+v %s", status, jobResult, body)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+group.ID+"/control", nil, "")
	control := decodeInto[struct {
		State    string `json:"execution_state"`
		Revision int64  `json:"revision"`
	}](t, body)
	status, body = f.request(t, "PATCH", "/api/v1/groups/"+group.ID+"/control", map[string]any{"state": "paused", "reason": "owner pause", "expected_revision": control.Revision}, "")
	if status != 200 {
		t.Fatalf("pause group control: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/jobs", map[string]any{"goal_id": goal.ID, "agent_id": agent.ID, "event_key": "must-not-queue", "payload": map[string]string{}}, "")
	if status != 409 {
		t.Fatalf("paused group accepted job: %d %s", status, body)
	}
	if conversation.ID == "" || group.Main == "" {
		t.Fatal("fixture did not create conversations")
	}
	if err := f.store.IntegrityCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
}
