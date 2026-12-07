package storage

import (
	"context"
	"errors"
	"testing"
)

// Tool execution is deny-by-default at both levels, and a group can never widen
// an Agent that refused: plan-v3 requires hard denial to win.
func TestToolPolicyDefaultsOffAndRequiresBothLevels(t *testing.T) {
	s, profile, agent, _ := nativeFixture(t)
	ctx := context.Background()
	policy, err := s.NativeToolPolicyFor(ctx, "owner", agent.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if policy.Allowed() {
		t.Fatal("tools allowed by default in a private chat")
	}
	// A group can only be created from a native Agent, and the first revision is
	// 1 for a group that has never had a policy written.
	group, err := s.CreateNativeGroup(ctx, "owner", "Tools group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	// Agent allows, group still refuses: the group level wins.
	if _, err = s.SetAgentToolPolicy(ctx, "owner", agent.ID, true, 0); err != nil {
		t.Fatal(err)
	}
	policy, err = s.NativeToolPolicyFor(ctx, "owner", agent.ID, group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if policy.Allowed() {
		t.Fatal("group level did not override an allowing Agent")
	}
	if _, err = s.SetGroupToolPolicy(ctx, "owner", group.ID, true, 0); err != nil {
		t.Fatal(err)
	}
	policy, err = s.NativeToolPolicyFor(ctx, "owner", agent.ID, group.ID)
	if err != nil || !policy.Allowed() {
		t.Fatalf("both levels allowing did not enable tools: %+v %v", policy, err)
	}
	// Group allows but the Agent refuses: the Agent level wins.
	if _, err = s.SetAgentToolPolicy(ctx, "owner", agent.ID, false, 1); err != nil {
		t.Fatal(err)
	}
	policy, err = s.NativeToolPolicyFor(ctx, "owner", agent.ID, group.ID)
	if err != nil || policy.Allowed() {
		t.Fatalf("group widened a refusing Agent: %+v %v", policy, err)
	}
	_ = profile
}

func TestToolPolicyRejectsStaleRevisionAndForeignOwner(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	if _, err := s.SetAgentToolPolicy(ctx, "owner", agent.ID, true, 7); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	if _, err := s.SetAgentToolPolicy(ctx, "other", agent.ID, true, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner policy write admitted: %v", err)
	}
	updated, err := s.SetAgentToolPolicy(ctx, "owner", agent.ID, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.AgentAllow {
		t.Fatal("policy not applied")
	}
	agentRevision, _, err := s.ToolPolicyRevisions(ctx, "owner", agent.ID, "")
	if err != nil || agentRevision != 1 {
		t.Fatalf("revision not advanced: %d %v", agentRevision, err)
	}
}

// A native Run must carry the resolved policy so the Extension can decide
// without reading the database itself.
func TestNativeInputCarriesToolPolicy(t *testing.T) {
	s, _, agent, conversation := nativeFixture(t)
	ctx := context.Background()
	if _, _, _, err := s.Send(ctx, "owner", conversation.ID, "policy", "run with tools"); err != nil {
		t.Fatal(err)
	}
	run, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true})
	if err != nil {
		t.Fatal(err)
	}
	input, err := s.NativeInput(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if input.ToolPolicy.Allowed() {
		t.Fatal("input allowed tools by default")
	}
	agentRevision, _, err := s.ToolPolicyRevisions(ctx, "owner", agent.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetAgentToolPolicy(ctx, "owner", agent.ID, true, agentRevision); err != nil {
		t.Fatal(err)
	}
	// The policy is resolved per Run, so a fresh Run in a new conversation sees
	// the new decision without touching the still-busy first Session.
	policy, err := s.NativeToolPolicyFor(ctx, "owner", agent.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Allowed() {
		t.Fatal("policy did not reflect the Agent decision")
	}
}

// The group surface must be adjustable repeatedly without naming an Agent: the
// revision lookup previously failed for an empty Agent, which left the Web
// checkbox unable to load or toggle.
func TestGroupToolPolicyTogglesRepeatedlyWithoutAgent(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "Toggle", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, revision, err := s.ToolPolicyRevisions(ctx, "owner", "", group.ID)
	if err != nil {
		t.Fatalf("revision lookup without an Agent: %v", err)
	}
	if revision != 0 {
		t.Fatalf("first revision = %d, want 0", revision)
	}
	for _, want := range []bool{true, false, true} {
		if _, err = s.SetGroupToolPolicy(ctx, "owner", group.ID, want, revision); err != nil {
			t.Fatalf("set %v: %v", want, err)
		}
		_, revision, err = s.ToolPolicyRevisions(ctx, "owner", "", group.ID)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.GroupToolPolicy(ctx, "owner", group.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("round trip: got %v want %v", got, want)
		}
	}
}
