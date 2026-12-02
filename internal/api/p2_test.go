package api

import (
	"bytes"
	"context"
	"testing"

	"groupbot/internal/storage"
)

func p2ContainsJSON(body []byte, value string) bool { return bytes.Contains(body, []byte(value)) }

func TestP2OwnerGovernanceAndCrossGroupAPIs(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := context.Background()
	profile, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{Name: "P2 API profile", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	providerAgent, err := f.store.CreateNativeAgent(ctx, owner, "Provider", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	requesterAgent, err := f.store.CreateNativeAgent(ctx, owner, "Requester", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := f.store.CreateNativeGroup(ctx, owner, "Provider", []string{providerAgent.ID})
	if err != nil {
		t.Fatal(err)
	}
	requester, err := f.store.CreateNativeGroup(ctx, owner, "Requester", []string{requesterAgent.ID})
	if err != nil {
		t.Fatal(err)
	}

	status, body := f.request(t, "PATCH", "/api/v1/groups/"+requester.ID+"/charter", map[string]any{"expected_revision": 0, "decision_rules": []string{"Owner review"}, "quality_requirements": []string{"Evidence"}, "budget_policy": "one request", "boundaries": []string{"No chat sharing"}, "updated_by": "owner"}, "")
	if status != 200 {
		t.Fatalf("charter: %d %s", status, body)
	}
	charter := decodeInto[storage.GroupCharter](t, body)
	if status, _ = f.request(t, "PATCH", "/api/v1/groups/"+requester.ID+"/charter", map[string]any{"expected_revision": 0, "updated_by": "owner"}, ""); status != 409 {
		t.Fatalf("stale charter status=%d", status)
	}

	status, body = f.request(t, "POST", "/api/v1/groups/"+requester.ID+"/proposals", map[string]any{"title": "Bounded exchange", "body": "Use approved artifacts only."}, "")
	if status != 201 {
		t.Fatalf("proposal: %d %s", status, body)
	}
	proposal := decodeInto[storage.GroupProposal](t, body)
	status, body = f.request(t, "PATCH", "/api/v1/proposals/"+proposal.ID, map[string]any{"status": "open", "expected_revision": proposal.Revision}, "")
	if status != 200 {
		t.Fatalf("open proposal: %d %s", status, body)
	}
	proposal = decodeInto[storage.GroupProposal](t, body)
	status, body = f.request(t, "PATCH", "/api/v1/proposals/"+proposal.ID, map[string]any{"status": "accepted", "decision": "accepted", "decision_basis": "Owner review", "expected_revision": proposal.Revision}, "")
	if status != 200 || !p2ContainsJSON(body, "accepted") {
		t.Fatalf("accept proposal: %d %s", status, body)
	}

	status, body = f.request(t, "POST", "/api/v1/groups/"+provider.ID+"/capabilities", map[string]any{"tag": "test-review", "description": "Review bounded evidence", "constraints": "Approved artifacts only"}, "")
	if status != 201 {
		t.Fatalf("capability: %d %s", status, body)
	}
	capability := decodeInto[storage.GroupCapability](t, body)
	status, body = f.request(t, "GET", "/api/v1/groups/"+requester.ID+"/capabilities/discover?tag=test-review&after=0&limit=20", nil, "")
	if status != 200 || !p2ContainsJSON(body, capability.ID) {
		t.Fatalf("discover: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/groups/"+requester.ID+"/cross-group-requests", map[string]any{"capability_id": capability.ID, "title": "Review result", "request_text": "Please review the approved report."}, "")
	if status != 201 {
		t.Fatalf("cross-group request: %d %s", status, body)
	}
	request := decodeInto[storage.CrossGroupRequest](t, body)
	status, body = f.request(t, "POST", "/api/v1/cross-group-requests/"+request.ID+"/review", map[string]any{"status": "accepted", "expected_revision": request.Revision}, "")
	if status != 200 || !p2ContainsJSON(body, "accepted") {
		t.Fatalf("accept cross-group request: %d %s", status, body)
	}
	_ = charter
}
