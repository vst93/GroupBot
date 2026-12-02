package api

import (
	"net/http"
	"strings"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestDriveCandidateNativeOwnerPreview(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := t.Context()
	profile, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{Name: "Drive fixture", BinaryPath: "/unused/pi", CWD: t.TempDir(), TrustMode: "personal_trusted_local", MaxRunSeconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := f.store.CreateNativeAgent(ctx, owner, "Reviewer", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := f.store.CreateNativeGroup(ctx, owner, "Delivery", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := f.store.CreateGoal(ctx, owner, group.ID, storage.GoalSpec{Title: "Check release", Objective: "Inspect release tasks", AcceptanceCriteria: []string{"review complete"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.TransitionGoal(ctx, owner, goal.ID, "start", goal.Revision); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/goals/" + goal.ID + "/drive-candidate/" + agent.ID
	preview := func(reason string, id string) {
		t.Helper()
		status, body := f.request(t, "GET", path, nil, "")
		got := decodeInto[storage.DriveSelection](t, body)
		if status != 200 || got.Reason != reason {
			t.Fatalf("want %s, got %d %s", reason, status, body)
		}
		if id == "" {
			if got.Candidate != nil {
				t.Fatalf("unexpected candidate: %s", body)
			}
			return
		}
		if got.Candidate == nil || got.Candidate.TaskID != id || got.Candidate.ConversationID != group.MainConversationID {
			t.Fatalf("want task %s in main conversation, got %s", id, body)
		}
	}
	preview("drive_inactive", "")
	if status, body := f.request(t, "PATCH", "/api/v1/agents/"+agent.ID+"/drive", map[string]any{"initiative_level": 2, "enabled": true, "focus": "review"}, ""); status != 200 {
		t.Fatalf("set Drive: %d %s", status, body)
	}
	preview("idle", "")
	createTask := func(title string, deps ...string) storage.Task {
		t.Helper()
		status, body := f.request(t, "POST", "/api/v1/groups/"+group.ID+"/tasks", map[string]any{"goal_id": goal.ID, "title": title, "target": title, "target_version": "v1", "work_type": "release", "lane": "review", "depends_on": deps}, "")
		if status != 201 {
			t.Fatalf("create task: %d %s", status, body)
		}
		return decodeInto[storage.Task](t, body)
	}
	first := createTask("Check inputs")
	createTask("Review after input check", first.ID)
	preview("ready", first.ID)
	preferred := createTask("REVIEW independent component")
	later := createTask("Review later component")
	before, err := f.store.EventCursor(ctx, owner, group.MainConversationID)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		preview("ready", preferred.ID)
	}
	state, err := f.store.ConversationRunState(ctx, owner, group.MainConversationID)
	if err != nil || state.Cursor != before || len(state.Runs) != 0 {
		t.Fatalf("unexpected group event or run after cursor %d: %+v, %v", before, state, err)
	}
	jobs, err := f.store.Jobs(ctx, owner, group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("unexpected jobs: %+v, %v", jobs, err)
	}
	task, err := f.store.Task(ctx, owner, preferred.ID)
	if err != nil || task.Status != "pending" || task.ClaimRunID != "" {
		t.Fatalf("preview changed task: %+v, %v", task, err)
	}
	// Owner selection is a separate, explicit write. The displayed snapshot is
	// submitted back so the server can reject a changed goal/Drive/task state.
	status, body := f.request(t, "GET", path, nil, "")
	if status != http.StatusOK {
		t.Fatalf("candidate snapshot: %d %s", status, body)
	}
	selected := decodeInto[storage.DriveSelection](t, body)
	if selected.Candidate == nil || selected.Candidate.TaskID != preferred.ID {
		t.Fatalf("candidate snapshot: %+v", selected)
	}
	status, body = f.request(t, "POST", path+"/dispatch", selected.Candidate, "")
	if status != http.StatusCreated {
		t.Fatalf("dispatch candidate: %d %s", status, body)
	}
	firstJob := decodeInto[storage.SchedulerJob](t, body)
	if firstJob.TaskID != preferred.ID || firstJob.EventKey != "drive/"+goal.ID+"/"+preferred.ID+"/"+agent.ID || firstJob.Status != "queued" {
		t.Fatalf("unexpected Drive Job: %+v", firstJob)
	}
	status, body = f.request(t, "POST", path+"/dispatch", selected.Candidate, "")
	if status != http.StatusOK {
		t.Fatalf("idempotent dispatch: %d %s", status, body)
	}
	secondJob := decodeInto[storage.SchedulerJob](t, body)
	if secondJob.ID != firstJob.ID {
		t.Fatalf("duplicate dispatch created another Job: %+v vs %+v", firstJob, secondJob)
	}
	jobs, err = f.store.Jobs(ctx, owner, group.ID)
	if err != nil || len(jobs) != 1 || jobs[0].ID != firstJob.ID {
		t.Fatalf("dispatch jobs: %+v, %v", jobs, err)
	}
	preview("ready", later.ID)

	createTask("REVIEW stale candidate")
	drive, err := f.store.Drive(ctx, owner, agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	drive, err = f.store.UpdateDrive(ctx, owner, agent.ID, storage.DrivePatch{ExpectedRevision: drive.Revision, InitiativeLevel: 2, Enabled: true, Focus: "stale"})
	if err != nil {
		t.Fatal(err)
	}
	status, body = f.request(t, "GET", path, nil, "")
	if status != http.StatusOK {
		t.Fatalf("stale candidate snapshot: %d %s", status, body)
	}
	staleSelection := decodeInto[storage.DriveSelection](t, body)
	if staleSelection.Candidate == nil || !strings.Contains(staleSelection.Candidate.Title, "stale") {
		t.Fatalf("stale candidate: %+v", staleSelection)
	}
	drive, err = f.store.UpdateDrive(ctx, owner, agent.ID, storage.DrivePatch{ExpectedRevision: drive.Revision, InitiativeLevel: 2, Enabled: true, Focus: "changed"})
	if err != nil {
		t.Fatal(err)
	}
	status, body = f.request(t, "POST", path+"/dispatch", staleSelection.Candidate, "")
	if status != http.StatusConflict {
		t.Fatalf("stale Drive snapshot accepted: %d %s", status, body)
	}
	resp, err := f.server.Client().Get(f.server.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous preview: %d", resp.StatusCode)
	}
	legacy := setup(t, runtime.Mock{})
	if status, body := legacy.request(t, "GET", path, nil, ""); status != http.StatusConflict {
		t.Fatalf("default mode preview: %d %s", status, body)
	}
}
