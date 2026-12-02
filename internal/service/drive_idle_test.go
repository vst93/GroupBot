package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestEnabledDriveDoesNotManufactureModelWorkWhenIdle(t *testing.T) {
	store, agent, _ := setup(t)
	defer store.Close()
	group, err := store.CreateGroup(context.Background(), "owner", "idle Drive group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.UpdateDrive(context.Background(), "owner", agent.ID, storage.DrivePatch{ExpectedRevision: 0, InitiativeLevel: 3, Focus: "explore", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	svc, err := Start(store, runtimeFunc(func(context.Context, runtime.Request, func(string) error) (runtime.Result, error) {
		calls.Add(1)
		return runtime.Result{Usage: runtime.Usage{Source: "fixture"}}, nil
	}), 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	select {
	case <-time.After(1200 * time.Millisecond):
	}
	if calls.Load() != 0 {
		t.Fatalf("idle Drive manufactured model work: group=%s calls=%d", group.ID, calls.Load())
	}
}
