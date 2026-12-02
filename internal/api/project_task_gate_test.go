package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

// These synthetic signed receipts exercise authorization and completion rules.
// TestOwnerImportsIndependentProjectTests separately runs the real Go command.
func TestProjectTaskRequiresSameVersionArtifactAndAttempt(t *testing.T) {
	ctx := t.Context()
	f := setupNativeReferences(t)
	commit := strings.Repeat("a", 40)
	group, task, run, _ := claimedArtifactTask(t, f, storage.TaskSpec{Title: "Test manifest", WorkType: "implementation", Target: "project", TargetVersion: "git:" + commit, Lane: "execute", RequiredTest: storage.TestReceiptChecker, RequiredCheck: "utf8-json-syntax/v1"})
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(New(f.service, testToken, Options{NativeDevelopment: true, TestReceiptPublicKey: key}))
	defer server.Close()
	client := fixture{server, f.service, f.store}
	call := func(id, name string, args map[string]any) runtime.ToolResult {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		return f.store.ExecuteTool(ctx, run.ID, runtime.ToolCall{CallID: id, Name: name, Arguments: raw})
	}
	submit := func(id, version string) storage.Artifact {
		t.Helper()
		result := call(id, "register_artifact", map[string]any{"task_id": task.ID, "kind": "source", "title": id, "summary": "Author reports success", "version": "git:" + version, "content_hash": fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("{}")))})
		if result.Error != "" {
			t.Fatal(result.Error)
		}
		return decodeInto[storage.Artifact](t, result.Output)
	}
	attest := func(a storage.Artifact) {
		t.Helper()
		exit := 0
		r := storage.TestReceipt{ExecutionID: uuid.NewString(), ArtifactID: a.ID, TaskID: task.ID, SourceRunID: a.SourceRunID, Commit: strings.TrimPrefix(a.Version, "git:"), Command: storage.TestReceiptCommand, OutputSHA256: strings.Repeat("0", 64), ExitCode: &exit}
		r.Signature = ed25519.Sign(private, receiptPayload(r))
		if status, body := client.request(t, "POST", "/api/v1/artifacts/"+a.ID+"/test-receipts", r, ""); status != 200 {
			t.Fatalf("attestation %d %s", status, body)
		}
	}
	check := func(a storage.Artifact) {
		t.Helper()
		if r, err := f.store.CheckArtifactJSON(ctx, owner, a.ID, []byte("{}")); err != nil || !r.Passed {
			t.Fatalf("JSON %+v %v", r, err)
		}
	}
	blocked := func(key string, a storage.Artifact) {
		t.Helper()
		if result := call(key, "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "Success"}); result.Error != "task_verified_artifact_required" {
			t.Fatalf("%s: %+v", key, result)
		}
		if status, body := client.request(t, "POST", "/api/v1/artifacts/"+a.ID+"/review", map[string]any{"decision": "approve", "expected_revision": 1}, ""); status != 409 {
			t.Fatalf("approval %d %s", status, body)
		}
	}
	wrong := submit("wrong-version", strings.Repeat("b", 40))
	attest(wrong)
	check(wrong)
	blocked("wrong-commit", wrong)
	jsonOnly := submit("json-only", commit)
	check(jsonOnly)
	blocked("no-test", jsonOnly)
	testOnly := submit("test-only", commit)
	attest(testOnly)
	blocked("separate-artifacts", testOnly)
	check(testOnly)
	if status, body := client.request(t, "POST", "/api/v1/artifacts/"+testOnly.ID+"/review", map[string]any{"decision": "reject", "expected_revision": 1}, ""); status != 200 {
		t.Fatalf("reject %d %s", status, body)
	}
	blocked("rejected", jsonOnly)
	attest(jsonOnly)
	// Evidence from a previous Run cannot complete a reclaimed Task.
	if result := call("release", "update_task", map[string]any{"task_id": task.ID, "action": "release"}); result.Error != "" {
		t.Fatal(result.Error)
	}
	if err = f.store.Fail(ctx, run, "fixture-ended"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = f.store.SendMessage(ctx, owner, group.MainConversationID, "second-attempt", "Recheck", []string{run.AgentID}); err != nil {
		t.Fatal(err)
	}
	run, err = f.store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result := call("claim", "claim_task", map[string]any{"task_id": task.ID}); result.Error != "" {
		t.Fatal(result.Error)
	}
	second := submit("second", commit)
	blocked("old-run", second)
	attest(second)
	blocked("second-no-json", second)
	check(second)
	if result := call("complete", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "Both checks passed"}); result.Error != "" {
		t.Fatal(result.Error)
	}
	got, err := f.store.Task(ctx, owner, task.ID)
	if err != nil || got.Status != "completed" || got.CompletionRunID != run.ID || got.RequiredTest != storage.TestReceiptChecker || got.RequiredCheck != "utf8-json-syntax/v1" {
		t.Fatalf("final task %+v %v", got, err)
	}
}

func TestProjectTaskRequirementRejectsUnsupportedOrUnpinnedVersion(t *testing.T) {
	f := setupNativeReferences(t)
	group, _, _, _ := claimedArtifactTask(t, f, storage.TaskSpec{Title: "Normal", WorkType: "document", Target: "note", TargetVersion: "1", Lane: "execute"})
	for _, tc := range []struct{ checker, version string }{{"unknown", "git:" + strings.Repeat("a", 40)}, {storage.TestReceiptChecker, "current"}, {storage.TestReceiptChecker, "git:HEAD"}, {storage.TestReceiptChecker, strings.Repeat("a", 40)}} {
		if status, body := f.request(t, "POST", "/api/v1/groups/"+group.ID+"/tasks", map[string]any{"title": "Bad criterion", "work_type": "implementation", "target": "other", "target_version": tc.version, "lane": "execute", "required_test": tc.checker}, ""); status != 409 {
			t.Fatalf("%+v: %d %s", tc, status, body)
		}
	}
}
