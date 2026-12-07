package storage

import (
	"context"
	"errors"
	"testing"
)

// UpdateAgentWithDetails is the only edit path the Web shell uses for Agent
// configuration; it must not disturb identity, runtime or membership.
func TestUpdateAgentDetailsKeepsIdentityAndMembership(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	target := agents[0]
	name, personality, instructions := "Renamed", "terse", "review diffs"
	updated, err := s.UpdateAgentWithDetails(ctx, "owner", target.ID, &name, &instructions, &personality)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != target.ID || updated.Runtime != target.Runtime || updated.Name != name {
		t.Fatalf("unexpected update result: %+v", updated)
	}
	if updated.Personality != personality || updated.Instructions != instructions {
		t.Fatalf("details not applied: %+v", updated)
	}
	members, err := s.Members(ctx, "owner", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range members {
		if m.AgentID == target.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("rename dropped membership")
	}
	if _, err = s.UpdateAgentWithDetails(ctx, "other", target.ID, &name, nil, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-owner update admitted")
	}
}

func TestUpdateGroupNameAndLeaderValidation(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	name := "Renamed group"
	leader := agents[0].ID
	updated, err := s.UpdateGroup(ctx, "owner", g.ID, &name, &leader)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != name || updated.LeaderID != leader {
		t.Fatalf("unexpected group update: %+v", updated)
	}
	// A leader who is not an active member is rejected rather than silently stored.
	outsider, err := s.CreateAgent(ctx, "owner", "Outsider", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateGroup(ctx, "owner", g.ID, nil, &outsider.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-member leader accepted: %v", err)
	}
	// An empty leader clears the assignment.
	empty := ""
	cleared, err := s.UpdateGroup(ctx, "owner", g.ID, nil, &empty)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.LeaderID != "" {
		t.Fatalf("leader not cleared: %+v", cleared)
	}
}

// A native group only admits native Agents: addMember compares the Agent runtime
// against the group's own mode. The Web form must offer the same subset.
func TestNativeGroupAdmitsOnlyNativeAgents(t *testing.T) {
	s, profile, native, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "Native group", []string{native.ID})
	if err != nil {
		t.Fatal(err)
	}
	mock, err := s.CreateAgent(ctx, "owner", "Mock", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", group.ID, mock.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mock agent admitted to native group: %v", err)
	}
	second, err := s.CreateNativeAgent(ctx, "owner", "Second", "", profile.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", group.ID, second.ID, true); err != nil {
		t.Fatalf("native agent rejected: %v", err)
	}
	members, err := s.Members(ctx, "owner", group.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("membership not applied: %+v %v", members, err)
	}
}

// Creating a group with several members must accept the leader in the same
// transaction; assigning a non-member leader would store an unusable group.
func TestCreateGroupAssignsLeaderOnlyFromMembers(t *testing.T) {
	s, _, agents := groupFixture(t)
	ctx := context.Background()
	created, err := s.CreateGroupWithLeader(ctx, "owner", "With leader", []string{agents[0].ID, agents[1].ID}, agents[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if created.LeaderID != agents[1].ID {
		t.Fatalf("leader not applied: %+v", created)
	}
	reloaded, err := s.Group(ctx, "owner", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.LeaderID != agents[1].ID {
		t.Fatalf("leader not persisted: %+v", reloaded)
	}
	outsider, err := s.CreateAgent(ctx, "owner", "Outsider", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateGroupWithLeader(ctx, "owner", "Bad leader", []string{agents[0].ID}, outsider.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-member leader accepted: %v", err)
	}
	// The rejected creation must not leave a half-built group behind.
	groups, err := s.Groups(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		if g.Name == "Bad leader" {
			t.Fatal("failed creation left a group")
		}
	}
}
