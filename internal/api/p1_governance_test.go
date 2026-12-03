package api

import (
	"bytes"
	"context"
	"testing"
	"time"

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

func TestP1ReflectionOwnerAPIsKeepQueueDisabledUntilConfigured(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := context.Background()
	profile, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{Name: "Reflection profile", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := f.store.CreateNativeAgent(ctx, owner, "Reflection member", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := f.store.CreateNativeGroup(ctx, owner, "Reflection API", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	status, body := f.request(t, "GET", "/api/v1/groups/"+group.ID+"/reflection-control", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(`"enabled":false`)) {
		t.Fatalf("default reflection control: %d %s", status, body)
	}
	// This test exercises Owner queue/control APIs. Stop the scheduler before
	// enabling reflection so it cannot consume and reject the fixture request
	// while the test is checking ClaimReflection.
	f.service.Close()
	queued, err := f.store.EnqueueReflection(ctx, owner, group.ID, "", "", "owner.requested", "api-reflection")
	if err != nil {
		t.Fatal(err)
	}
	status, body = f.request(t, "PATCH", "/api/v1/groups/"+group.ID+"/reflection-control", map[string]any{"expected_revision": 0, "enabled": true, "daily_run_limit": 2}, "")
	if status != 200 {
		t.Fatalf("enable reflection control: %d %s", status, body)
	}
	claimed, err := f.store.ClaimReflection(ctx, owner, "api-worker", time.Minute)
	if err != nil || claimed.ID != queued.ID {
		t.Fatalf("claim reflection: %+v %v", claimed, err)
	}
	status, body = f.request(t, "POST", "/api/v1/reflections/"+claimed.ID+"/complete", map[string]any{"worker": "api-worker", "status": "completed", "result": "bounded candidate"}, "")
	if status != 200 {
		t.Fatalf("complete reflection: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/reflections/"+claimed.ID+"/strategy", map[string]any{"reflection_id": claimed.ID, "title": "Keep review", "proposal": "Require Owner approval before applying a change."}, "")
	if status != 201 {
		t.Fatalf("strategy proposal: %d %s", status, body)
	}
	proposal := decodeInto[storage.StrategyProposal](t, body)
	status, body = f.request(t, "POST", "/api/v1/strategy-proposals/"+proposal.ID+"/review", map[string]any{"decision": "approve", "expected_revision": proposal.Revision}, "")
	if status != 200 || !bytes.Contains(body, []byte(`"status":"approved"`)) {
		t.Fatalf("strategy review: %d %s", status, body)
	}
}
