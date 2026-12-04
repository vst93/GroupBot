package api

import (
	"net/http"
	"os"
	"testing"

	"groupbot/internal/storage"
)

func TestWindowsWorkspaceRegistrationUsesStableIdentityAndRejectsDuplicate(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := t.Context()
	path := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	profile, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{
		Name: "Pi Profile", BinaryPath: binary, CWD: path, TrustMode: "personal_trusted_local", MaxRunSeconds: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := f.store.CreateNativeAgent(ctx, owner, "Pi member", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := f.store.CreateNativeGroup(ctx, owner, "Native group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}

	endpoint := "/api/v1/groups/" + group.ID + "/workspaces"
	status, body := f.request(t, "POST", endpoint, map[string]string{"name": "Existing workspace", "path": path}, "")
	if status != http.StatusCreated {
		t.Fatalf("identified workspace registration returned %d, want 201: %s", status, body)
	}
	first := decodeInto[storage.WorkspaceRoot](t, body)
	status, body = f.request(t, "POST", endpoint, map[string]string{"name": "Alias workspace", "path": path + string(os.PathSeparator) + "."}, "")
	if status != http.StatusConflict {
		t.Fatalf("canonical duplicate workspace registration returned %d, want 409: %s", status, body)
	}
	status, body = f.request(t, "GET", endpoint, nil, "")
	if status != http.StatusOK {
		t.Fatalf("list workspaces returned %d: %s", status, body)
	}
	list := decodeInto[struct{ Items []storage.WorkspaceRoot }](t, body)
	if len(list.Items) != 1 || list.Items[0].ID != first.ID || list.Items[0].RootPath != first.RootPath {
		t.Fatalf("duplicate alias changed workspace grants: %+v", list.Items)
	}
	t.Log("Owner API registered a Windows directory using stable handle identity and rejected its canonical duplicate")
}
