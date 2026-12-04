//go:build linux

package pirpc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"groupbot/internal/api"
	native "groupbot/internal/execution/pi"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func TestNativeProductTaskArtifactEvidence(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("explicit native product test")
	}
	spec, provider, _ := fixture(t)
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if value := os.Getenv(key); value != "" {
			spec.Env = append(spec.Env, key+"="+value)
		}
	}
	root := t.TempDir()
	store, err := storage.OpenNativeDevelopment(filepath.Join(root, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	extension, err := filepath.Abs("../../extensions/pi/groupbot.ts")
	if err != nil {
		t.Fatal(err)
	}
	port := &native.ChatPort{Extension: extension, Env: spec.Env}
	worker, err := service.StartNative(store, runtime.Mock{}, 2, 16384, port, filepath.Join(root, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	const token = "task-fixture-owner"
	server := httptest.NewServer(api.New(worker, token, api.Options{NativeDevelopment: true}))
	port.APIURL = server.URL
	defer func() { worker.Close(); server.Close(); store.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	request := func(method, path string, body any, key string, want int) []byte {
		t.Helper()
		data, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, method, server.URL+"/api/v1"+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err = io.ReadAll(response.Body)
		if err != nil || response.StatusCode != want {
			t.Fatalf("%s %d %s %v", path, response.StatusCode, data, err)
		}
		return data
	}
	decode := func(data []byte, value any) {
		t.Helper()
		if err := json.Unmarshal(data, value); err != nil {
			t.Fatal(err)
		}
	}
	var p storage.NativeProfile
	decode(request("POST", "/profiles", map[string]any{"name": "Task fixture", "binary_path": spec.Binary, "cwd": spec.CWD, "trust_mode": "personal_trusted_local", "trust_acknowledged": true, "max_run_seconds": 45}, "", 201), &p)
	var agent storage.Agent
	decode(request("POST", "/agents", map[string]any{"name": "Native task worker", "runtime": "pi-native", "profile_id": p.ID, "profile_generation": p.Generation}, "", 201), &agent)
	var reviewer storage.Agent
	decode(request("POST", "/agents", map[string]any{"name": "Native reviewer", "runtime": "pi-native", "profile_id": p.ID, "profile_generation": p.Generation}, "", 201), &reviewer)
	var group storage.Group
	decode(request("POST", "/groups", map[string]any{"name": "Native task group", "native": true, "member_ids": []string{agent.ID, reviewer.ID}}, "", 201), &group)
	groupPath := "/groups/" + group.ID
	request("PATCH", groupPath+"/native-autonomy", map[string]any{"enabled": true, "expected_revision": 0}, "", 200)
	var task storage.Task
	decode(request("POST", "/groups/"+group.ID+"/tasks", map[string]any{"title": "Manifest", "work_type": "document", "target": "manifest", "target_version": "1", "lane": "execute", "required_check": "utf8-json-syntax/v1", "native_agent_id": agent.ID}, "", 201), &task)
	var next storage.Task
	decode(request("POST", "/groups/"+group.ID+"/tasks", map[string]any{"title": "Read manifest", "work_type": "document", "target": "report", "target_version": "1", "lane": "execute", "native_agent_id": reviewer.ID, "depends_on": []string{task.ID}}, "", 201), &next)
	complete := map[string]any{"task_id": task.ID, "action": "complete", "note": "Verified manifest"}
	provider.mu.Lock()
	provider.taskTools = []fixtureTool{{"list_tasks", map[string]any{}}, {"claim_task", map[string]any{"task_id": task.ID}}, {"register_artifact", map[string]any{"task_id": task.ID, "kind": "document", "title": "Native manifest", "summary": "Claimed valid", "content_hash": fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("{}")))}}, {"update_task", complete}, {"update_task", complete}}
	hookErrors := make(chan error, 1)
	provider.beforeTaskTool = func(index int) error {
		if index != 4 {
			return nil
		}
		artifacts, e := store.Artifacts(ctx, "owner", group.ID)
		if e != nil || len(artifacts) != 1 {
			return fmt.Errorf("artifact missing %v", e)
		}
		current, e := store.Task(ctx, "owner", task.ID)
		if e != nil || current.Status != "claimed" {
			return fmt.Errorf("premature completion %v", e)
		}
		req, e := http.NewRequestWithContext(ctx, "PUT", server.URL+"/api/v1/artifacts/"+artifacts[0].ID+"/checks/json", bytes.NewBufferString("{}"))
		if e != nil {
			return e
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, e := server.Client().Do(req)
		if e != nil {
			return e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			e = fmt.Errorf("owner check %d", resp.StatusCode)
		}
		hookErrors <- e
		return e
	}
	provider.mu.Unlock()
	var sent struct {
		Run  storage.Run   `json:"run"`
		Runs []storage.Run `json:"runs"`
	}
	decode(request("POST", "/conversations/"+group.MainConversationID+"/messages", map[string]any{"content": "invoke native task sequence", "mentions": []string{agent.ID}}, "native-task-sequence", 202), &sent)
	runID := sent.Run.ID
	if runID == "" && len(sent.Runs) > 0 {
		runID = sent.Runs[0].ID
	}
	if runID == "" {
		t.Fatal("missing Run")
	}
	for {
		signal := worker.EventSignal()
		r, e := store.Run(ctx, "owner", runID)
		if e != nil {
			t.Fatal(e)
		}
		if r.Status != "queued" && r.Status != "running" {
			if r.Status != "completed" {
				code := ""
				if r.ErrorCode != nil {
					code = *r.ErrorCode
				}
				audits, _, _ := store.NativeCollaborationAudits(ctx, "owner", group.ID, 0, 100)
				t.Fatalf("native task Run failed code=%s calls=%d audits=%+v", code, provider.count(), audits)
			}
			break
		}
		select {
		case <-signal:
		case <-ctx.Done():
			t.Fatal("task Run timeout")
		}
	}
	select {
	case err = <-hookErrors:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("owner check not reached")
	}
	final, err := store.Task(ctx, "owner", task.ID)
	if err != nil || final.Status != "completed" || final.CompletionRunID != runID {
		t.Fatalf("native completion %+v %v", final, err)
	}
	artifacts, err := store.Artifacts(ctx, "owner", group.ID)
	if err != nil || len(artifacts) != 1 || artifacts[0].SourceRunID != runID || artifacts[0].Status != "submitted" {
		t.Fatalf("artifact %+v %v", artifacts, err)
	}
	jobs, err := store.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("unreviewed evidence queued a successor: %+v %v", jobs, err)
	}
	audits, _, err := store.NativeCollaborationAudits(ctx, "owner", group.ID, 0, 100)
	if err != nil || len(audits) != 5 || audits[3].Outcome != "refused" || audits[4].Outcome != "succeeded" {
		t.Fatalf("tool audit %+v %v", audits, err)
	}
	provider.mu.Lock()
	requests, _ := json.Marshal(provider.requests)
	count := len(provider.requests)
	provider.mu.Unlock()
	if count != 6 || !bytes.Contains(requests, []byte("task_verified_artifact_required")) || !bytes.Contains(requests, []byte(artifacts[0].ID)) {
		t.Fatalf("native tool results absent or extra calls count=%d", count)
	}
	provider.mu.Lock()
	provider.taskTools = append(provider.taskTools,
		fixtureTool{"claim_task", map[string]any{"task_id": next.ID}},
		fixtureTool{"update_task", map[string]any{"task_id": next.ID, "action": "complete", "note": "Reviewed manifest"}},
	)
	provider.mu.Unlock()
	reviewPath := "/artifacts/" + artifacts[0].ID + "/review"
	review := map[string]any{"decision": "approve", "note": "Verified manifest", "expected_revision": artifacts[0].Revision}
	request("POST", reviewPath, review, "", 200)
	request("POST", reviewPath, review, "", 409)
	var job storage.SchedulerJob
	for {
		wake := worker.EventSignal()
		jobs, err = store.Jobs(ctx, "owner", group.ID)
		if err != nil || len(jobs) != 1 || jobs[0].TaskID != next.ID {
			t.Fatalf("expected one successor Job: %+v %v", jobs, err)
		}
		job = jobs[0]
		if job.AgentID != reviewer.ID {
			t.Fatalf("successor assigned to Agent %s, want %s", job.AgentID, reviewer.ID)
		}
		if job.Status == "completed" {
			break
		}
		if job.Status != "queued" && job.Status != "leased" && job.Status != "waiting" {
			t.Fatalf("successor Job ended in state %s", job.Status)
		}
		select {
		case <-wake:
		case <-ctx.Done():
			t.Fatal("successor did not settle")
		}
	}
	successor, err := store.Task(ctx, "owner", next.ID)
	if err != nil || successor.Status != "completed" || successor.ClaimedBy != reviewer.ID || successor.CompletionRunID != job.RunID {
		t.Fatalf("assigned reviewer did not complete the successor: %+v %v", successor, err)
	}
	firstRun, err := store.Run(ctx, "owner", runID)
	if err != nil {
		t.Fatal(err)
	}
	nextRun, err := store.Run(ctx, "owner", job.RunID)
	if err != nil || nextRun.Status != "completed" || nextRun.AgentID != reviewer.ID || nextRun.SessionID == firstRun.SessionID || job.Attempt != 1 {
		t.Fatalf("unexpected successor Run: %+v %v", nextRun, err)
	}
	audits, _, err = store.NativeCollaborationAudits(ctx, "owner", group.ID, 0, 100)
	if err != nil || len(audits) != 7 {
		t.Fatalf("expected seven scoped tool audits: %d %v", len(audits), err)
	}
	for _, audit := range audits[5:] {
		if audit.Outcome != "succeeded" || audit.RunID != job.RunID || audit.AgentID != reviewer.ID {
			t.Fatalf("unexpected successor tool audit: %+v", audit)
		}
	}
	if count := provider.count(); count != 9 {
		t.Fatalf("expected six predecessor and three successor Provider requests, got %d", count)
	}
	t.Log("Owner approval woke one Job for the assigned reviewer. Two Pi Sessions performed seven audited tools and made nine local Provider requests.")
}
