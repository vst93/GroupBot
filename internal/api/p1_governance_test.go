package api

import (
	"context"
	"testing"

	"groupbot/internal/storage"
)

func TestP1GovernanceOwnerAPIsUseRevisionsAndBatchMemoryReview(t *testing.T) {
	f := setupNativeReferences(t)
	profile, err := f.store.SaveNativeProfile(context.Background(), owner, "", 0, storage.NativeProfile{Name: "Governance profile", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	makeAgent := func(name string) storage.Agent {
		t.Helper()
		status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": name, "runtime": "pi-native", "profile_id": profile.ID, "profile_generation": profile.Generation}, "")
		if status != 201 {
			t.Fatalf("agent: %d %s", status, body)
		}
		return decodeInto[storage.Agent](t, body)
	}
	lead := makeAgent("Governance lead")
	status, body := f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "Governance", "native": true, "member_ids": []string{lead.ID}}, "")
	if status != 201 {
		t.Fatalf("group: %d %s", status, body)
	}
	group := decodeInto[storage.Group](t, body)

	status, body = f.request(t, "GET", "/api/v1/groups/"+group.ID+"/checkpoint", nil, "")
	if status != 200 || len(body) == 0 {
		t.Fatalf("empty checkpoint: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/checkpoint", map[string]any{"objective": "API objective", "constraints": []string{"Owner review"}}, "")
	if status != 201 {
		t.Fatalf("checkpoint: %d %s", status, body)
	}
	checkpoint := decodeInto[storage.GroupCheckpoint](t, body)
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/blackboard", map[string]any{"key": "status", "value": "candidate", "expected_revision": 0}, "")
	if status != 200 {
		t.Fatalf("blackboard create: %d %s", status, body)
	}
	entry := decodeInto[storage.GroupBlackboardEntry](t, body)
	status, _ = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/blackboard", map[string]any{"key": "status", "value": "stale", "expected_revision": 0}, "")
	if status != 409 {
		t.Fatalf("stale blackboard status=%d", status)
	}

	base, err := f.store.CreateMemory(context.Background(), "owner", storage.MemorySpec{ScopeType: "group", GroupID: group.ID, Kind: "fact", Content: "source", Status: "active", Sensitivity: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := f.store.CreateMemory(context.Background(), "owner", storage.MemorySpec{ScopeType: "group", GroupID: group.ID, Kind: "experience", Content: "candidate experience", SourceRefs: []string{"memory:" + base.ID}, Status: "candidate", Sensitivity: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	status, body = f.request(t, "POST", "/api/v1/memories/review-batch", map[string]any{"items": []map[string]any{{"memory_id": candidate.ID, "expected_revision": candidate.Revision, "decision": "promote"}}}, "")
	if status != 200 || len(body) == 0 {
		t.Fatalf("memory batch: %d %s", status, body)
	}
	promoted, err := f.store.Memory(context.Background(), "owner", candidate.ID)
	if err != nil || promoted.Status != "active" {
		t.Fatalf("memory promotion: %+v %v", promoted, err)
	}
	_ = checkpoint
	_ = entry
}
