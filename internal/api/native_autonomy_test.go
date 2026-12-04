package api

import (
	"strings"
	"testing"

	"groupbot/internal/storage"
)

func TestNativeAutonomyPolicyAPIUsesOwnerRevisionAndAdmissionGate(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := t.Context()
	profile, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{Name: "Autonomy API", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := f.store.CreateNativeAgent(ctx, owner, "Autonomy member", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := f.store.CreateNativeGroup(ctx, owner, "Autonomy API group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	status, body := f.request(t, "GET", "/api/v1/groups/"+group.ID+"/native-autonomy", nil, "")
	if status != 200 || !strings.Contains(string(body), `"enabled":false`) {
		t.Fatalf("default policy: %d %s", status, body)
	}
	status, body = f.request(t, "PATCH", "/api/v1/groups/"+group.ID+"/native-autonomy", map[string]any{"enabled": true, "expected_revision": 0}, "")
	if status != 200 || !strings.Contains(string(body), `"revision":1`) {
		t.Fatalf("enable policy: %d %s", status, body)
	}
	status, _ = f.request(t, "PATCH", "/api/v1/groups/"+group.ID+"/native-autonomy", map[string]any{"enabled": false, "expected_revision": 0}, "")
	if status != 409 {
		t.Fatalf("stale policy revision accepted: %d", status)
	}
	if _, err = f.store.SetNativeAutonomyPolicy(ctx, owner, group.ID, false, 1); err != nil {
		t.Fatal(err)
	}
	legacyAgent, err := f.store.CreateAgent(ctx, owner, "Legacy policy probe", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	legacyGroup, err := f.store.CreateGroup(ctx, owner, "Non-native policy group", []string{legacyAgent.ID})
	if err != nil {
		t.Fatal(err)
	}
	status, _ = f.request(t, "GET", "/api/v1/groups/"+legacyGroup.ID+"/native-autonomy", nil, "")
	if status != 409 {
		t.Fatalf("non-native policy read accepted: %d", status)
	}
	status, _ = f.request(t, "PATCH", "/api/v1/groups/"+legacyGroup.ID+"/native-autonomy", map[string]any{"enabled": true, "expected_revision": 0}, "")
	if status != 409 {
		t.Fatalf("non-native policy write accepted: %d", status)
	}
}
