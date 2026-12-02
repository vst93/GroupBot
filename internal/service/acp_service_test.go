package service

import (
	"context"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestServiceDispatchesOwnerEnabledReflectionWithinBudget(t *testing.T) {
	store, err := storage.OpenNativeDevelopment(t.TempDir() + "/reflection.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agent, err := store.CreateAgent(context.Background(), "owner", "Reflection leader", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(context.Background(), "owner", "Reflection scheduler group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetReflectionControl(context.Background(), "owner", group.ID, 0, true, 1); err != nil {
		t.Fatal(err)
	}
	reflection, err := store.EnqueueReflection(context.Background(), "owner", group.ID, "", "", "owner.requested", "service-reflection")
	if err != nil {
		t.Fatal(err)
	}
	worker := runtimeFunc(func(ctx context.Context, request runtime.Request, emit func(string) error) (runtime.Result, error) {
		if err := emit("reflection result"); err != nil {
			return runtime.Result{}, err
		}
		return runtime.Result{Text: "reflection result", Usage: runtime.Usage{Source: "mock"}}, nil
	})
	service, err := Start(store, worker, 1, 16384)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	service.Changed()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		items, listErr := store.ReflectionRequests(context.Background(), "owner", group.ID, 10)
		if listErr != nil {
			t.Fatal(listErr)
		}
		for _, item := range items {
			if item.ID == reflection.ID && item.Status == "completed" && item.Result != "" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	items, err := store.ReflectionRequests(context.Background(), "owner", group.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	t.Fatalf("owner-enabled reflection was not settled: %+v", items)
}

func TestACPServiceSendsOnlyCurrentTurnToRuntime(t *testing.T) {
	store, err := storage.OpenNativeDevelopment(t.TempDir() + "/acp.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agent, err := store.CreateAgent(context.Background(), "owner", "ACP service agent", "", "acp", "acp-fixture")
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := store.CreateConversation(context.Background(), "owner", agent.ID, "ACP service conversation")
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan runtime.Request, 4)
	worker := runtimeFunc(func(ctx context.Context, request runtime.Request, emit func(string) error) (runtime.Result, error) {
		requests <- request
		if err := emit("bounded reply"); err != nil {
			return runtime.Result{}, err
		}
		return runtime.Result{Text: "bounded reply", Usage: runtime.Usage{Source: "fixture"}}, nil
	})
	service, err := Start(store, worker, 1, 16384)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	first := submit(t, service, conversation, "acp-first", "first turn")
	_ = next(t, requests)
	wait(t, service, first.ID, "completed")
	second := submit(t, service, conversation, "acp-second", "second turn")
	request := next(t, requests)
	if request.SessionID == "" || len(request.Context.Messages) != 1 || request.Context.Messages[0].Content != "second turn" {
		t.Fatalf("ACP received reconstructed history: %+v", request.Context)
	}
	wait(t, service, second.ID, "completed")
}
