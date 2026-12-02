package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"groupbot/internal/storage"
)

func TestProjectTaskWeb(t *testing.T) {
	if os.Getenv("GROUPBOT_TASK_GATE_WEB_TEST") != "1" {
		t.Skip("explicit browser test; build embedded Web first")
	}
	f := setupNativeReferences(t)
	commit := strings.Repeat("a", 40)
	group, task, run, tool := claimedArtifactTask(t, f, storage.TaskSpec{Title: "Browser test criterion", WorkType: "implementation", Target: "project", TargetVersion: "git:" + commit, Lane: "execute", RequiredTest: storage.TestReceiptChecker})
	artifact := decodeInto[storage.Artifact](t, tool("project", "register_artifact", map[string]any{"task_id": task.ID, "title": "Review candidate", "kind": "source", "version": "git:" + commit, "summary": "Fixture awaiting test evidence"}))
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(New(f.service, testToken, Options{NativeDevelopment: true, TestReceiptPublicKey: key}))
	defer server.Close()
	receipts := []storage.TestReceipt{}
	for _, exit := range []int{1, 0} {
		r := storage.TestReceipt{ExecutionID: uuid.NewString(), ArtifactID: artifact.ID, TaskID: task.ID, SourceRunID: run.ID, Commit: commit, Command: storage.TestReceiptCommand, OutputSHA256: strings.Repeat("0", 64), ExitCode: &exit}
		r.Signature = ed25519.Sign(private, receiptPayload(r))
		receipts = append(receipts, r)
	}
	profile, e := f.store.SaveNativeProfile(t.Context(), owner, "", 0, storage.NativeProfile{Name: "Browser task worker", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 30})
	if e != nil {
		t.Fatal(e)
	}
	agent, e := f.store.CreateNativeAgent(t.Context(), owner, "Assigned native worker", "", profile.ID, profile.Generation)
	if e != nil {
		t.Fatal(e)
	}
	nativeGroup, e := f.store.CreateNativeGroup(t.Context(), owner, "Native task browser", []string{agent.ID})
	if e != nil {
		t.Fatal(e)
	}
	data, err := json.Marshal(map[string]any{"origin": server.URL, "token": testToken, "group_id": group.ID, "artifact_id": artifact.ID, "commit": commit, "receipts": receipts, "native_group_id": nativeGroup.ID, "native_agent_id": agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	fixturePath := filepath.Join(t.TempDir(), "fixture.json")
	if err = os.WriteFile(fixturePath, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "../../scripts/smoke-project-task.mjs", fixturePath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v\n%s", err, output)
	}
	t.Log(string(output))
	items, err := f.store.Artifacts(t.Context(), owner, group.ID)
	if err != nil || len(items) != 1 || items[0].Status != "approved" {
		t.Fatalf("review result %+v %v", items, err)
	}
	for _, r := range receipts {
		if _, err = f.store.TestReceipt(t.Context(), owner, artifact.ID, r.ExecutionID); err != nil {
			t.Fatal(err)
		}
	}
}
