//go:build windows

package pi

import (
	"context"
	"testing"
)

func TestWindowsSupervisorRefusesWithoutStartedJob(t *testing.T) {
	s := newSupervisor(nil)
	if err := s.pin(context.Background()); err == nil {
		t.Fatal("unstarted supervisor was treated as observable")
	}
	if !s.stop() {
		t.Fatal("unstarted supervisor did not stop cleanly")
	}
	s.close()
}
