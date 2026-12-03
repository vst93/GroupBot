package api

import (
	"bytes"
	"encoding/json"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestHumanInboxListsOwnerActionItemsWithoutApprovalArguments(t *testing.T) {
	f := setup(t, runtime.Mock{})
	agent, _ := f.conversation(t)
	status, body := f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "Inbox group", "member_ids": []string{agent.ID}}, "")
	if status != 201 {
		t.Fatalf("create group: %d %s", status, body)
	}
	group := decodeInto[struct {
		ID string `json:"id"`
	}](t, body)
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/goals", map[string]any{"title": "Paused goal", "objective": "Needs owner attention", "acceptance_criteria": []string{"review"}}, "")
	if status != 201 {
		t.Fatalf("create goal: %d %s", status, body)
	}
	goal := decodeInto[struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}](t, body)
	status, body = f.request(t, "POST", "/api/v1/goals/"+goal.ID+"/transition", map[string]any{"action": "start", "expected_revision": goal.Revision}, "")
	if status != 200 {
		t.Fatalf("start goal: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/goals/"+goal.ID+"/transition", map[string]any{"action": "pause", "expected_revision": goal.Revision + 1}, "")
	if status != 200 {
		t.Fatalf("pause goal: %d %s", status, body)
	}
	otherAgent, err := f.store.CreateAgent(t.Context(), "other-owner", "Other owner agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	otherGroup, err := f.store.CreateGroup(t.Context(), "other-owner", "Other owner's group", []string{otherAgent.ID})
	if err != nil {
		t.Fatal(err)
	}
	otherGoal, err := f.store.CreateGoal(t.Context(), "other-owner", otherGroup.ID, storage.GoalSpec{Title: "Private paused goal", Objective: "Must not leak", AcceptanceCriteria: []string{"private"}})
	if err != nil {
		t.Fatal(err)
	}
	otherGoal, err = f.store.TransitionGoal(t.Context(), "other-owner", otherGoal.ID, "start", otherGoal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	otherGoal, err = f.store.TransitionGoal(t.Context(), "other-owner", otherGoal.ID, "pause", otherGoal.Revision)
	if err != nil {
		t.Fatal(err)
	}

	status, body = f.request(t, "GET", "/api/v1/human-inbox", nil, "")
	if status != 200 {
		t.Fatalf("human inbox: %d %s", status, body)
	}
	var response struct {
		Items []struct {
			Kind    string `json:"kind"`
			ID      string `json:"id"`
			GroupID string `json:"group_id"`
			Title   string `json:"title"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Items) != 1 || response.Items[0].Kind != "goal" || response.Items[0].ID != goal.ID || response.Items[0].GroupID != group.ID {
		t.Fatalf("inbox should contain only this owner's actionable record: %+v", response.Items)
	}
	if response.Items[0].ID == otherGoal.ID || response.Items[0].Title == "Private paused goal" {
		t.Fatal("inbox leaked another owner's private goal")
	}
}

func TestHumanInboxSurfacesInterruptedACPGroupRun(t *testing.T) {
	f := setup(t, runtime.Mock{})
	acpAgent, err := f.store.CreateAgent(t.Context(), "owner", "ACP inbox agent", "", "acp", "acp-fixture")
	if err != nil {
		t.Fatal(err)
	}
	group, err := f.store.CreateGroup(t.Context(), "owner", "ACP inbox group", []string{acpAgent.ID})
	if err != nil {
		t.Fatal(err)
	}
	// This test creates and interrupts the Run directly. Keep the background
	// executor from claiming it before the explicit ClaimAvailable call.
	f.service.Close()
	if _, _, _, err = f.store.SendMessage(t.Context(), "owner", group.MainConversationID, "acp-inbox", "run then recover", []string{acpAgent.ID}); err != nil {
		t.Fatal(err)
	}
	run, err := f.store.ClaimAvailable(t.Context(), storage.ClaimLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.store.Interrupt(t.Context(), run, "acp_failed"); err != nil {
		t.Fatal(err)
	}
	status, body := f.request(t, "GET", "/api/v1/human-inbox", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(`"kind":"run"`)) || !bytes.Contains(body, []byte(run.ID)) {
		t.Fatalf("interrupted ACP run missing from inbox: %d %s", status, body)
	}
}
