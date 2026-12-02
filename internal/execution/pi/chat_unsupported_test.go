//go:build !linux && !darwin && !windows

package pi

import (
	"context"
	"testing"
)

func TestUnsupportedPortRefusesBeforeDelivery(t *testing.T) {
	got := (ChatPort{}).Run(context.Background(), ChatSpec{}, "test", func(ChatEvent) error {
		t.Fatal("unexpected delivery")
		return nil
	})
	if got != (ChatResult{Code: "native_platform_unsupported", Stopped: true}) {
		t.Fatalf("unexpected result: %+v", got)
	}
}
