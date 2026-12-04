package storage

import (
	"context"
	"errors"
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
		t.Fatalf("enabled native policy did not admit bound Job: %+v %v", claimed, err)
	}
	policy, err = s.SetNativeAutonomyPolicy(ctx, "owner", group.ID, false, policy.Revision)
	if err != nil || policy.Enabled || policy.Revision != 2 {
		t.Fatalf("disable native autonomy: %+v %v", policy, err)
	}
}
