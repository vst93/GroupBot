package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

// Build a local-only test project. Both executions use the same committed
// source. An explicit fixture input exercises failure followed by success.
func receiptProject(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for path, body := range map[string]string{"go.mod": "module local.test/receipt\n\ngo 1.22\n", "project_test.go": `package project
import ("os"; "testing")
func TestDelivery(t *testing.T) { if os.Getenv("FIXTURE_READY") != "yes" {t.Fatal("fixture is not ready")} }
`} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %s %v", args[0], out, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	git("add", "go.mod", "project_test.go")
	git("-c", "user.name=GroupBot test", "-c", "user.email=fixture@example.invalid", "commit", "--quiet", "-m", "Local test project")
	return dir, git("rev-parse", "HEAD")
}

// Independent encoding used by the runner and the owner's verification.
func receiptPayload(r storage.TestReceipt) []byte {
	return fmt.Appendf(nil, "groupbot/test-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n%d\n", r.ExecutionID, r.ArtifactID, r.TaskID, r.SourceRunID, r.Commit, r.Command, r.OutputSHA256, *r.ExitCode)
}

func TestOwnerImportsIndependentProjectTests(t *testing.T) {
	ctx := t.Context()
	dir, commit := receiptProject(t)
	f := setupNativeReferences(t)
	group, task, run, tool := claimedArtifactTask(t, f, storage.TaskSpec{Title: "Deliver tested project", WorkType: "implementation", Target: "project", TargetVersion: "git:" + commit, Lane: "execute", RequiredTest: storage.TestReceiptChecker})
	artifact := decodeInto[storage.Artifact](t, tool("project", "register_artifact", map[string]any{"task_id": task.ID, "title": "Project revision", "kind": "source", "version": "git:" + commit, "summary": "Author reports passing tests"}))
	next, err := f.store.CreateTask(ctx, owner, group.ID, "", storage.TaskSpec{Title: "Use tested project", WorkType: "document", Target: "report", TargetVersion: "1", Lane: "execute", DependsOn: []string{task.ID}})
	if err != nil {
		t.Fatal(err)
	}
	complete := func(key string) runtime.ToolResult {
		raw, _ := json.Marshal(map[string]any{"task_id": task.ID, "action": "complete", "note": "Tests passed"})
		return f.store.ExecuteTool(ctx, run.ID, runtime.ToolCall{CallID: key, Name: "update_task", Arguments: raw})
	}
	blocked := func(key string) {
		t.Helper()
		if result := complete(key); result.Error != "task_verified_artifact_required" {
			t.Fatalf("%s completion: %+v", key, result)
		}
		jobs, e := f.store.Jobs(ctx, owner, group.ID)
		if e != nil || len(jobs) != 0 {
			t.Fatalf("premature jobs %+v %v", jobs, e)
		}
		if status, _ := f.request(t, "POST", "/api/v1/artifacts/"+artifact.ID+"/review", map[string]any{"decision": "approve", "expected_revision": 1}, ""); status != 409 {
			t.Fatalf("premature approval %d", status)
		}
	}
	blocked("no-test")
	path := "/api/v1/artifacts/" + artifact.ID + "/test-receipts"
	if status, body := f.request(t, "POST", path, map[string]any{}, ""); status != 409 || !bytes.Contains(body, []byte(`"test_signer_unconfigured"`)) {
		t.Fatalf("unconfigured signer: %d", status)
	}
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(New(f.service, testToken, Options{NativeDevelopment: true, TestReceiptPublicKey: key}))
	t.Cleanup(server.Close)
	client := fixture{server, f.service, f.store}
	for _, method := range []string{"GET", "POST"} {
		endpoint := path
		if method == "GET" {
			endpoint += "/" + uuid.NewString()
		}
		req, err := http.NewRequestWithContext(ctx, method, server.URL+endpoint, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("anonymous %s: %d", method, resp.StatusCode)
		}
	}
	if status, _ := client.request(t, "GET", path+"/"+uuid.NewString(), nil, ""); status != 404 {
		t.Fatalf("absent receipt: %d", status)
	}
	cursor, err := f.store.EventCursor(ctx, owner, group.MainConversationID)
	if err != nil {
		t.Fatal(err)
	}
	var accepted []storage.RecordedTestReceipt
	for _, ready := range []string{"no", "yes"} {
		testCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		cmd := exec.CommandContext(testCtx, "go", "test", "-count=1", "./...")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local", "GOFLAGS=", "FIXTURE_READY="+ready)
		output, err := cmd.CombinedOutput()
		cancel()
		exit := 0
		if ready == "no" {
			var failed *exec.ExitError
			if !errors.As(err, &failed) || failed.ExitCode() != 1 || !bytes.Contains(output, []byte("fixture is not ready")) {
				t.Fatalf("expected project failure: %s %v", output, err)
			}
			exit = failed.ExitCode()
		} else if err != nil || !bytes.Contains(output, []byte("local.test/receipt")) {
			t.Fatalf("expected project pass: %s %v", output, err)
		}
		r := storage.TestReceipt{ExecutionID: uuid.NewString(), ArtifactID: artifact.ID, TaskID: task.ID, SourceRunID: run.ID, Commit: commit, Command: "go test -count=1 ./...", OutputSHA256: fmt.Sprintf("%x", sha256.Sum256(output)), ExitCode: &exit}
		r.Signature = ed25519.Sign(private, receiptPayload(r))
		status, body := client.request(t, "POST", path, r, "")
		if status != 200 {
			t.Fatalf("import: %d %s", status, body)
		}
		got := decodeInto[storage.RecordedTestReceipt](t, body)
		if !reflect.DeepEqual(got.TestReceipt, r) || !bytes.Equal(got.PublicKey, key) || got.RecordedAt == "" || !ed25519.Verify(key, receiptPayload(got.TestReceipt), got.Signature) {
			t.Fatal("stored result did not verify")
		}
		if exit != 0 {
			blocked("test-failed")
		}
		accepted = append(accepted, got)
		status, body = client.request(t, "POST", path, r, "")
		if status != 200 || !reflect.DeepEqual(decodeInto[storage.RecordedTestReceipt](t, body), got) {
			t.Fatal("duplicate import changed execution")
		}
		proof, _ := json.Marshal(map[string]any{"receipt": got, "combined_output": string(output)})
		t.Logf("fixture proof %s", proof)
	}
	for _, want := range accepted {
		status, body := client.request(t, "GET", path+"/"+want.ExecutionID, nil, "")
		if status != 200 || !reflect.DeepEqual(decodeInto[storage.RecordedTestReceipt](t, body), want) {
			t.Fatal("missing execution history")
		}
	}
	sample := accepted[1].TestReceipt
	if _, err := f.store.TestReceipt(ctx, "other", artifact.ID, sample.ExecutionID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
	if _, err := f.store.RecordTestReceipt(ctx, "other", artifact.ID, key, sample); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("foreign import: %v", err)
	}
	for _, tc := range []string{"tampered", "unknown-signer", "artifact", "task", "run", "commit", "id-collision", "omitted-exit"} {
		t.Run(tc, func(t *testing.T) {
			r := sample
			r.ExecutionID = uuid.NewString()
			signer := private
			switch tc {
			case "unknown-signer":
				_, other, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				signer = other
			case "artifact":
				r.ArtifactID = uuid.NewString()
			case "task":
				r.TaskID = uuid.NewString()
			case "run":
				r.SourceRunID = uuid.NewString()
			case "commit":
				r.Commit = strings.Repeat("0", 40)
			case "id-collision":
				r.ExecutionID = accepted[0].ExecutionID
			}
			r.Signature = ed25519.Sign(signer, receiptPayload(r))
			if tc == "tampered" {
				r.OutputSHA256 = strings.Repeat("1", 64)
			}
			if tc == "omitted-exit" {
				r.ExitCode = nil
			}
			status, body := client.request(t, "POST", path, r, "")
			if status != 409 {
				t.Fatalf("invalid import: %d %s", status, body)
			}
		})
	}
	events, err := f.store.Events(ctx, owner, group.MainConversationID, cursor, 20)
	receipts := 0
	for _, e := range events {
		if e.Type == "artifact.test_recorded" {
			receipts++
		}
	}
	if err != nil || receipts != 2 {
		t.Fatalf("execution audit: %+v %v", events, err)
	}
	items, err := f.store.Artifacts(ctx, owner, group.ID)
	if err != nil || len(items) != 1 || items[0].Status != "submitted" || items[0].Revision != 1 {
		t.Fatalf("unexpected review: %+v %v", items, err)
	}
	for range 2 {
		if result := complete("tested-complete"); result.Error != "" {
			t.Fatal(result.Error)
		}
	}
	jobs, err := f.store.Jobs(ctx, owner, group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("unreviewed tested evidence woke successor %+v %v", jobs, err)
	}
	if status, body := client.request(t, "POST", "/api/v1/artifacts/"+artifact.ID+"/review", map[string]any{"decision": "approve", "expected_revision": 1}, ""); status != 200 {
		t.Fatalf("approval %d %s", status, body)
	}
	jobs, err = f.store.Jobs(ctx, owner, group.ID)
	if err != nil || len(jobs) != 1 || jobs[0].TaskID != next.ID {
		t.Fatalf("approved evidence did not wake successor %+v %v", jobs, err)
	}
}
