//go:build linux || darwin || windows

package pirpc

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"groupbot/internal/api"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func TestNativeProductSchedulerRespectsUnknownCost(t *testing.T) {
	port, spec, provider, _ := productFixture(t)
	port.Env = spec.Env
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	root := t.TempDir()
	store, err := storage.OpenNativeDevelopment(filepath.Join(root, "data", "groupbot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	profile, err := store.SaveNativeProfile(ctx, "owner", "", 0, storage.NativeProfile{
		Name: "Scheduled work fixture", BinaryPath: spec.Binary, CWD: spec.CWD, AgentDir: spec.AgentDir,
		TrustMode: "personal_trusted_local", MaxRunSeconds: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := store.CreateNativeAgent(ctx, "owner", "Scheduled Pi member", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateNativeGroup(ctx, "owner", "Scheduled Pi group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := service.StartNative(store, runtime.Mock{}, 2, 16384, &port, filepath.Join(root, "runtimes", "pi-native"))
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	const token = "fixture-scheduler-owner"
	server := httptest.NewServer(api.New(worker, token, api.Options{NativeDevelopment: true}))
	defer server.Close()
	request := func(method, path string, payload, result any, want int) {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, method, server.URL+"/api/v1"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, resp.StatusCode, want)
		}
		if result != nil {
			if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
				t.Fatal(err)
			}
		}
	}
	groupPath := "/groups/" + group.ID
	createGoal := func(title string) storage.Goal {
		t.Helper()
		var goal storage.Goal
		request("POST", groupPath+"/goals", map[string]any{
			"title": title, "objective": "Verify scheduled native settlement", "acceptance_criteria": []string{"One observed Pi turn"},
		}, &goal, http.StatusCreated)
		goalPath := "/goals/" + goal.ID
		// Allow two runs. Only the cost guard should block the second claim.
		request("PATCH", goalPath+"/budget", map[string]any{"expected_revision": 0, "daily_run_limit": 2, "daily_cost_limit_usd": 1}, nil, http.StatusOK)
		request("POST", goalPath+"/transition", map[string]any{"action": "start", "expected_revision": goal.Revision}, &goal, http.StatusOK)
		return goal
	}
	createJob := func(goal storage.Goal, key string, want int) storage.SchedulerJob {
		t.Helper()
		var job storage.SchedulerJob
		var result any
		if want == http.StatusCreated {
			result = &job
		}
		request("POST", groupPath+"/jobs", map[string]any{
			"goal_id": goal.ID, "agent_id": agent.ID, "event_key": key, "payload": map[string]string{"marker": key},
		}, result, want)
		return job
	}
	waitCompleted := func(job storage.SchedulerJob) storage.SchedulerJob {
		t.Helper()
		for {
			wake := worker.EventSignal()
			request("GET", "/jobs/"+job.ID, nil, &job, http.StatusOK)
			switch job.Status {
			case "completed":
				if job.RunID == "" || job.Attempt != 1 || job.Fence != 1 || job.LeaseOwner != "" {
					t.Fatalf("invalid Job settlement: status=%s attempt=%d fence=%d", job.Status, job.Attempt, job.Fence)
				}
				return job
			case "queued", "leased", "waiting":
			default:
				t.Fatalf("Job ended in state %s with code %s", job.Status, job.ErrorCode)
			}
			select {
			case <-wake:
			case <-ctx.Done():
				t.Fatalf("Job did not complete, last state %s", job.Status)
			}
		}
	}

	goal := createGoal("Cost-constrained Goal")
	createJob(goal, "before-owner-enable", http.StatusConflict)
	request("PATCH", groupPath+"/native-autonomy", map[string]any{"enabled": true, "expected_revision": 0}, nil, http.StatusOK)
	first := waitCompleted(createJob(goal, "first-scheduled-turn", http.StatusCreated))
	var run storage.Run
	request("GET", "/runs/"+first.RunID, nil, &run, http.StatusOK)
	if run.Runtime != "pi-native" || run.Status != "completed" || run.GroupID != group.ID || run.AgentID != agent.ID || run.NativeFence == 0 || provider.count() != 1 {
		t.Fatalf("unexpected native settlement: runtime=%s status=%s fence=%d requests=%d", run.Runtime, run.Status, run.NativeFence, provider.count())
	}
	var budget storage.GoalBudget
	request("GET", "/goals/"+goal.ID+"/budget", nil, &budget, http.StatusOK)
	if budget.RunsUsedToday != 1 || budget.RunsReserved != 0 || !budget.CostUsageUnknown || budget.CostUsedTodayUSD != nil {
		t.Fatalf("unexpected Goal budget after native settlement: %+v", budget)
	}
	blocked := createJob(goal, "blocked-by-unknown-cost", http.StatusCreated)
	control := createGoal("Independent Goal")
	waitCompleted(createJob(control, "independent-scheduled-turn", http.StatusCreated))
	request("GET", "/jobs/"+blocked.ID, nil, &blocked, http.StatusOK)
	if blocked.Status != "queued" || blocked.Attempt != 0 || blocked.Fence != 0 || blocked.RunID != "" || provider.count() != 2 {
		t.Fatalf("scheduler crossed the unknown-cost gate: status=%s attempt=%d fence=%d requests=%d", blocked.Status, blocked.Attempt, blocked.Fence, provider.count())
	}
	t.Log("Owner enabled the policy and a Goal Job settled through Pi. Unknown cost blocked a second claim while another Goal completed. The local Provider received two requests.")
}
