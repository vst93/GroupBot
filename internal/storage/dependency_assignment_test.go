package storage

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestDependencyWakeRepairsOnlyUnclaimedNativeJobs(t *testing.T) {
	s, profile, predecessorAgent, _ := nativeFixture(t)
	ctx := t.Context()
	reviewer, err := s.CreateNativeAgent(ctx, "owner", "Assigned reviewer", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateNativeGroup(ctx, "owner", "Assignment repair", []string{predecessorAgent.ID, reviewer.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetNativeAutonomyPolicy(ctx, "owner", group.ID, true, 0); err != nil {
		t.Fatal(err)
	}
	predecessor, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{
		Title: "Predecessor", WorkType: "document", Target: "manifest", TargetVersion: "1", Lane: "execute", NativeAgentID: predecessorAgent.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE tasks SET status='completed' WHERE id=?", predecessor.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		attempt   int
		wantAgent string
	}{
		{"unclaimed", 0, reviewer.ID},
		{"previously_claimed", 1, predecessorAgent.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{
				Title: tc.name, WorkType: "document", Target: tc.name, TargetVersion: "1", Lane: "execute",
				NativeAgentID: reviewer.ID, DependsOn: []string{predecessor.ID},
			})
			if err != nil {
				t.Fatal(err)
			}
			// Reproduce a Job enqueued by the former routing logic.
			job, err := s.CreateJob(ctx, "owner", JobSpec{
				GroupID: group.ID, TaskID: task.ID, AgentID: predecessorAgent.ID,
				EventKey: "task-dependency/" + task.ID, Payload: json.RawMessage(`{"legacy":true}`),
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET attempt=?,fence=? WHERE id=?", tc.attempt, tc.attempt, job.ID); err != nil {
				t.Fatal(err)
			}
			tx, err := s.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			for range 2 {
				if err = enqueueReadyDependentJobs(ctx, tx, Run{GroupID: group.ID, AgentID: predecessorAgent.ID}, predecessor.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
			got, err := s.Job(ctx, "owner", job.ID)
			if err != nil || got.AgentID != tc.wantAgent || got.Attempt != tc.attempt || got.Fence != int64(tc.attempt) || got.Status != "queued" {
				t.Fatalf("dependent Job assignment=%s status=%s attempt=%d fence=%d: %v", got.AgentID, got.Status, got.Attempt, got.Fence, err)
			}
			claim, err := s.ClaimJob(ctx, "worker", time.Minute)
			if tc.attempt == 0 {
				if err != nil || claim.ID != job.ID || claim.AgentID != reviewer.ID || claim.Attempt != 1 {
					t.Fatalf("repaired Job was not claimable by the assigned Agent: %+v %v", claim, err)
				}
			} else if !errors.Is(err, ErrNotFound) {
				t.Fatalf("misrouted Job acquired another attempt: %+v %v", claim, err)
			}
		})
	}
	var retargeted int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM events WHERE conversation_id=? AND type='scheduler.job_retargeted'", group.MainConversationID).Scan(&retargeted); err != nil || retargeted != 1 {
		t.Fatalf("expected one retarget audit, got %d: %v", retargeted, err)
	}
}
