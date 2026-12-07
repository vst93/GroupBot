package pi

import (
	"strings"
	"testing"
)

// The macOS process policy is a per-Profile choice. The strict variant is what
// blocked launcher shims: Volta, nvm, Homebrew and wrapper entry points resolve
// their own path by forking, so Pi died before answering the RPC handshake.
func TestSeatbeltPolicyReflectsProfileChoice(t *testing.T) {
	strict := seatbeltPolicy(true)
	if !strings.Contains(strict, "deny process-fork") {
		t.Fatalf("strict policy must deny child processes: %q", strict)
	}
	relaxed := seatbeltPolicy(false)
	if strings.Contains(relaxed, "deny process-fork") {
		t.Fatalf("default policy must not deny child processes: %q", relaxed)
	}
	if !strings.HasPrefix(relaxed, "(version 1)(allow default)") {
		t.Fatalf("policy must keep the base allow rule: %q", relaxed)
	}
}
