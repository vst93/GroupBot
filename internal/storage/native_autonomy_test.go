package storage

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestNativeAutonomyPolicyIsOwnerControlledAndGatesBackgroundJobs(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "supervised native group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := s.NativeAutonomyPolicy(ctx, "owner", group.ID)
	if err != nil || policy.Enabled || policy.Revision != 0 {
		t.Fatalf("native autonomy was enabled by default: %+v %v", policy, err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "bounded native goal", Objective: "test supervised admission", AcceptanceCriteria: []string{"bounded claim"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "before-policy"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("disabled native policy accepted Goal Job: %v", err)
	}
	policy, err = s.SetNativeAutonomyPolicy(ctx, "owner", group.ID, true, 0)
	if err != nil || !policy.Enabled || policy.Revision != 1 {
		t.Fatalf("enable native autonomy: %+v %v", policy, err)
	}
	if _, err = s.SetNativeAutonomyPolicy(ctx, "owner", group.ID, false, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale native autonomy revision accepted: %v", err)
	}
	if _, err = s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, AgentID: agent.ID, EventKey: "unbound-after-policy"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("enabled native policy accepted unbound Job: %v", err)
	}
	job, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "bound-after-policy"})
	if err != nil {
		t.Fatalf("enabled native policy rejected Goal Job: %v", err)
	}
	claimed, err := s.ClaimJob(ctx, "native-supervisor", time.Minute)
	if err != nil || claimed.ID != job.ID {
		t.Fatalf("enabled native policy did not admit bound Goal Job: %+v %v", claimed, err)
	}
	if _, err = s.FinishJob(ctx, claimed.ID, "native-supervisor", claimed.Fence, "completed", "", ""); err != nil {
		t.Fatalf("finish Goal Job: %v", err)
	}
	task, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "Task-bound native work", WorkType: "document", Target: "bounded-work", TargetVersion: "1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatalf("create Task-bound work: %v", err)
	}
	taskJob, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, TaskID: task.ID, AgentID: agent.ID, EventKey: "task-bound-after-policy"})
	if err != nil || taskJob.GoalID != goal.ID {
		t.Fatalf("enabled native policy rejected Task Job: %+v %v", taskJob, err)
	}
	claimed, err = s.ClaimJob(ctx, "native-supervisor", time.Minute)
	if err != nil || claimed.ID != taskJob.ID || claimed.TaskID != task.ID {
		t.Fatalf("enabled native policy did not admit bound Task Job: %+v %v", claimed, err)
	}
	queuedBeforeDisable, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "queued-before-policy-disable"})
	if err != nil {
		t.Fatalf("create queued Job before policy disable: %v", err)
	}
	policy, err = s.SetNativeAutonomyPolicy(ctx, "owner", group.ID, false, policy.Revision)
	if err != nil || policy.Enabled || policy.Revision != 2 {
		t.Fatalf("disable native autonomy: %+v %v", policy, err)
	}
	if _, err = s.ClaimJob(ctx, "native-supervisor", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled native policy claimed queued Job: %v", err)
	}
	queuedState, err := s.Job(ctx, "owner", queuedBeforeDisable.ID)
	if err != nil || queuedState.Status != "queued" {
		t.Fatalf("policy disable changed queued Job: %+v %v", queuedState, err)
	}
	leasedState, err := s.Job(ctx, "owner", claimed.ID)
	if err != nil || leasedState.Status != "leased" || leasedState.LeaseOwner != "native-supervisor" {
		t.Fatalf("policy disable cancelled leased Job: %+v %v", leasedState, err)
	}
	if _, err = s.FinishJob(ctx, claimed.ID, "native-supervisor", claimed.Fence, "completed", "", ""); err != nil {
		t.Fatalf("finish leased Job after policy disable: %v", err)
	}
}

func TestNativeAutonomyPolicyRevisionCASHasOneConcurrentWinner(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "concurrent policy group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	const attempts = 8
	results := make(chan error, attempts)
	var wait sync.WaitGroup
	for range attempts {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, updateErr := s.SetNativeAutonomyPolicy(ctx, "owner", group.ID, true, 0)
			results <- updateErr
		}()
	}
	wait.Wait()
	close(results)
	var winners, conflicts int
	for updateErr := range results {
		switch {
		case updateErr == nil:
			winners++
		case errors.Is(updateErr, ErrConflict):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent policy update error: %v", updateErr)
		}
	}
	if winners != 1 || conflicts != attempts-1 {
		t.Fatalf("concurrent policy CAS results: winners=%d conflicts=%d", winners, conflicts)
	}
	policy, err := s.NativeAutonomyPolicy(ctx, "owner", group.ID)
	if err != nil || !policy.Enabled || policy.Revision != 1 {
		t.Fatalf("concurrent policy final state: %+v %v", policy, err)
	}
	conversation, err := s.Group(ctx, "owner", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, "owner", conversation.MainConversationID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var policyEvents int
	for _, event := range events {
		if event.Type == "native.autonomy_policy_updated" {
			policyEvents++
		}
	}
	if policyEvents != 1 {
		t.Fatalf("concurrent policy audit events=%d, want 1", policyEvents)
	}
}

func TestNativeAutonomyPolicyRejectsNonNativeGroups(t *testing.T) {
	s, _, _, _ := nativeFixture(t)
	ctx := context.Background()
	agent, err := s.CreateAgent(ctx, "owner", "Policy probe", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "non-native policy group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.NativeAutonomyPolicy(ctx, "owner", group.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("non-native policy read accepted: %v", err)
	}
	if _, err = s.SetNativeAutonomyPolicy(ctx, "owner", group.ID, true, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("non-native policy write accepted: %v", err)
	}
}
