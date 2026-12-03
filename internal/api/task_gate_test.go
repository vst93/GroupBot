package api

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestJSONTaskRequiresPassingArtifactFromClaimBeforeSuccessor(t *testing.T) {
	f := setupNativeReferences(t)
	f.service.Close()
	ctx := t.Context()
	agent, _ := f.conversation(t)
	group, err := f.store.CreateGroup(ctx, owner, "Evidence gate", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/groups/" + group.ID
	const checker = "utf8-json-syntax/v1"
	spec := map[string]any{"title": "Publish manifest", "work_type": "document", "target": "manifest", "target_version": "1", "lane": "execute", "required_check": "unrecognised"}
	if status, _ := f.request(t, "POST", base+"/tasks", spec, ""); status != 409 {
		t.Fatalf("unknown rule status %d", status)
	}
	spec["required_check"] = checker
	status, data := f.request(t, "POST", base+"/tasks", spec, "")
	if status != 201 {
		t.Fatalf("create: %d %s", status, data)
	}
	task := decodeInto[storage.Task](t, data)
	if task.RequiredCheck != checker {
		t.Fatalf("missing criterion: %+v", task)
	}
	status, data = f.request(t, "GET", "/api/v1/tasks/"+task.ID, nil, "")
	if status != 200 || decodeInto[storage.Task](t, data).RequiredCheck != checker {
		t.Fatal("criterion did not persist")
	}
	spec["target"] = "use manifest"
	spec["depends_on"] = []string{task.ID}
	delete(spec, "required_check")
	status, data = f.request(t, "POST", base+"/tasks", spec, "")
	if status != 201 {
		t.Fatal(string(data))
	}
	next := decodeInto[storage.Task](t, data)
	if _, _, _, err = f.store.SendMessage(ctx, owner, group.MainConversationID, "gate-work", "Prepare manifest", []string{agent.ID}); err != nil {
		t.Fatal(err)
	}
	run, err := f.store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tool := func(key, name string, args map[string]any) runtime.ToolResult {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		return f.store.ExecuteTool(ctx, run.ID, runtime.ToolCall{CallID: key, Name: name, Arguments: raw})
	}
	if got := tool("claim", "claim_task", map[string]any{"task_id": task.ID}); got.Error != "" {
		t.Fatal(got.Error)
	}
	complete := func(key string) runtime.ToolResult {
		return tool(key, "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "Manifest prepared"})
	}
	blocked := func(key string) {
		t.Helper()
		if got := complete(key); got.Error != "task_verified_artifact_required" {
			t.Fatalf("completion %s: %+v", key, got)
		}
		got, e := f.store.Task(ctx, owner, task.ID)
		if e != nil || got.Status != "claimed" || got.CompletionRunID != "" {
			t.Fatalf("task changed %+v %v", got, e)
		}
		jobs, e := f.store.Jobs(ctx, owner, group.ID)
		if e != nil || len(jobs) != 0 {
			t.Fatalf("premature wake %+v %v", jobs, e)
		}
	}
	submit := func(key, text string) storage.Artifact {
		t.Helper()
		got := tool(key, "register_artifact", map[string]any{"task_id": task.ID, "kind": "document", "title": "Manifest", "summary": "Author reports valid", "content_hash": fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text)))})
		if got.Error != "" {
			t.Fatal(got.Error)
		}
		return decodeInto[storage.Artifact](t, got.Output)
	}
	review := func(a storage.Artifact, decision string, want int) {
		t.Helper()
		code, b := f.request(t, "POST", "/api/v1/artifacts/"+a.ID+"/review", map[string]any{"decision": decision, "expected_revision": 1, "note": "Owner review"}, "")
		if code != want {
			t.Fatalf("review %s: %d %s", decision, code, b)
		}
	}
	blocked("no-artifact")
	bad := submit("invalid-manifest", "{")
	blocked("self-report")
	review(bad, "approve", 409)
	check, err := f.store.CheckArtifactJSON(ctx, owner, bad.ID, []byte("{"))
	if err != nil || check.Passed {
		t.Fatalf("invalid check: %+v %v", check, err)
	}
	blocked("failed-check")
	review(bad, "approve", 409)
	review(bad, "reject", 200)
	good := submit("corrected-manifest", "{}")
	review(good, "approve", 409)
	check, err = f.store.CheckArtifactJSON(ctx, owner, good.ID, []byte("{}"))
	if err != nil || !check.Passed {
		t.Fatalf("valid check: %+v %v", check, err)
	}
	review(good, "approve", 200)
	// Reclaiming the same Task in a later attempt requires that attempt's artifact.
	if got := tool("release", "update_task", map[string]any{"task_id": task.ID, "action": "release"}); got.Error != "" {
		t.Fatal(got.Error)
	}
	if err = f.store.Fail(ctx, run, "fixture_attempt_ended"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = f.store.SendMessage(ctx, owner, group.MainConversationID, "gate-second", "Check revised manifest", []string{agent.ID}); err != nil {
		t.Fatal(err)
	}
	run, err = f.store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := tool("reclaim", "claim_task", map[string]any{"task_id": task.ID}); got.Error != "" {
		t.Fatal(got.Error)
	}
	blocked("previous-attempt")
	second := submit("new-manifest", "[]")
	check, err = f.store.CheckArtifactJSON(ctx, owner, second.ID, []byte("[]"))
	if err != nil || !check.Passed {
		t.Fatalf("second receipt: %+v %v", check, err)
	}
	for range 2 {
		got := complete("complete-once")
		if got.Error != "" {
			t.Fatal(got.Error)
		}
		accepted := decodeInto[storage.Task](t, got.Output)
		if accepted.Status != "completed" || accepted.CompletionRunID != run.ID {
			t.Fatal(accepted)
		}
	}
	jobs, err := f.store.Jobs(ctx, owner, group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("unreviewed current evidence woke successor: %+v %v", jobs, err)
	}
	review(second, "approve", 200)
	jobs, err = f.store.Jobs(ctx, owner, group.ID)
	if err != nil || len(jobs) != 1 || jobs[0].TaskID != next.ID || jobs[0].Status != "queued" {
		t.Fatalf("approved current evidence did not wake successor: %+v %v", jobs, err)
	}
}
