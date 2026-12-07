package storage

import (
	"context"
	"testing"
)

// A private Agent must be able to answer "which groups am I in and who is
// there". The directory is bound to the Agent, so it can never read another
// Agent's memberships.
func TestNativeDirectoryListsOwnGroupsAndMembers(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	second, err := s.CreateNativeAgent(ctx, "owner", "Peer", "", mustProfile(t, s).ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateNativeGroupWithLeader(ctx, "owner", "Directory group", []string{agent.ID, second.ID}, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetGroupToolPolicy(ctx, "owner", group.ID, true, 0); err != nil {
		t.Fatal(err)
	}
	directory, err := s.NativeDirectory(ctx, "owner", agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if directory.AgentID != agent.ID || directory.AgentName != agent.Name {
		t.Fatalf("unexpected identity: %+v", directory)
	}
	if len(directory.Groups) != 1 {
		t.Fatalf("groups: %+v", directory.Groups)
	}
	got := directory.Groups[0]
	if got.ID != group.ID || got.Name != group.Name || got.LeaderID != second.ID || !got.Native {
		t.Fatalf("group projection: %+v", got)
	}
	if len(got.Members) != 2 {
		t.Fatalf("members: %+v", got.Members)
	}
	// A group the Agent is not in stays invisible.
	other, err := s.CreateNativeGroup(ctx, "owner", "Foreign", []string{second.ID})
	if err != nil {
		t.Fatal(err)
	}
	directory, err = s.NativeDirectory(ctx, "owner", agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range directory.Groups {
		if item.ID == other.ID {
			t.Fatal("directory leaked a group the Agent does not belong to")
		}
	}
}

func TestNativeDirectoryRejectsForeignAndArchivedAgents(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	if _, err := s.NativeDirectory(ctx, "other", agent.ID); err == nil {
		t.Fatal("cross-owner directory admitted")
	}
	if err := s.ArchiveAgent(ctx, "owner", agent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NativeDirectory(ctx, "owner", agent.ID); err == nil {
		t.Fatal("archived agent directory admitted")
	}
}

func mustProfile(t *testing.T, s *Store) NativeProfile {
	t.Helper()
	items, err := s.NativeProfiles(context.Background(), "owner")
	if err != nil || len(items) == 0 {
		t.Fatalf("profile fixture: %v", err)
	}
	return items[0]
}
