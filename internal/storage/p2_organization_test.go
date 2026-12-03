package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestP2CharterStrategyDiscoveryAndCrossGroupExchange(t *testing.T) {
	store, profile, leader, _ := nativeFixture(t)
	ctx := context.Background()
	providerAgent, err := store.CreateNativeAgent(ctx, "owner", "Provider", "Publishes testing evidence", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	requesterAgent, err := store.CreateNativeAgent(ctx, "owner", "Requester", "Finds specialist help", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := store.CreateNativeGroup(ctx, "owner", "Provider group", []string{leader.ID, providerAgent.ID})
	if err != nil {
		t.Fatal(err)
	}
	requester, err := store.CreateNativeGroup(ctx, "owner", "Requester group", []string{requesterAgent.ID})
	if err != nil {
		t.Fatal(err)
	}

	charter, err := store.UpsertGroupCharter(ctx, "owner", requester.ID, 0, GroupCharterSpec{DecisionRules: []string{"Owner reviews material changes"}, QualityRequirements: []string{"Evidence required"}, BudgetPolicy: "daily reflection limit 1", Boundaries: []string{"No cross-group memory or chat sharing"}}, "owner")
	if err != nil || charter.Revision != 1 {
		t.Fatalf("charter: %+v %v", charter, err)
	}
	if _, err = store.UpsertGroupCharter(ctx, "owner", requester.ID, 0, GroupCharterSpec{}, "owner"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale charter accepted: %v", err)
	}
	if _, _, _, err = store.SendMessage(ctx, "owner", requester.MainConversationID, "p2-native-proposal", "Propose a bounded organization change", []string{requesterAgent.ID}); err != nil {
		t.Fatal(err)
	}
	nativeRun := claimNative(t, store)
	if _, err = store.NativeInput(ctx, nativeRun); err != nil {
		t.Fatal(err)
	}
	if err = store.NativeDeliverySubmitted(ctx, nativeRun, "requester-native-id"); err != nil {
		t.Fatal(err)
	}
	if err = store.NativeDeliveryAccepted(ctx, nativeRun); err != nil {
		t.Fatal(err)
	}
	nativeProposal, err := store.NativeCollaboration(ctx, nativeRun.ID, nativeRun.SessionID, nativeRun.AgentID, nativeRun.GroupID, nativeRun.NativeFence, "propose_organization_change", "p2-proposal", json.RawMessage(`{"title":"Native proposal","body":"Keep approval required."}`))
	if err != nil || !containsJSON(nativeProposal, "Native proposal") {
		t.Fatalf("native organization proposal: %s %v", nativeProposal, err)
	}
	if err = store.CompleteNative(ctx, nativeRun, NativeOutcome{Text: "Proposal recorded", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}

	proposal, err := store.CreateGroupProposal(ctx, "owner", requester.ID, "Bounded specialist exchange", "Use approved artifacts only and keep the daily budget.", "", requesterAgent.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	proposal, err = store.TransitionGroupProposal(ctx, "owner", proposal.ID, "open", "", "", proposal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.AddProposalOpinion(ctx, "owner", proposal.ID, requesterAgent.ID, "support", "The boundary is clear."); err != nil {
		t.Fatal(err)
	}
	proposal, err = store.TransitionGroupProposal(ctx, "owner", proposal.ID, "accepted", "accepted with evidence", "Owner accepted the bounded exchange rule.", proposal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if proposal.Status != "accepted" {
		t.Fatalf("proposal status: %+v", proposal)
	}

	reflection, err := store.EnqueueReflection(ctx, "owner", requester.ID, "", "", "owner.requested", "p2-strategy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetReflectionControl(ctx, "owner", requester.ID, 0, true, 1); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimReflection(ctx, "owner", "p2-test-worker", 2*time.Minute)
	if err != nil || claimed.ID != reflection.ID {
		t.Fatalf("claim strategy reflection: %+v %v", claimed, err)
	}
	if _, err = store.CompleteReflection(ctx, "owner", claimed.ID, claimed.LeaseOwner, "completed", "Keep approved artifacts behind Owner review.", ""); err != nil {
		t.Fatal(err)
	}
	strategy, err := store.CreateStrategyProposal(ctx, "owner", claimed.ID, "Approved artifact exchange", "Require approved artifacts and explicit exchange acceptance.")
	if err != nil {
		t.Fatal(err)
	}
	strategy, err = store.ReviewStrategyProposal(ctx, "owner", strategy.ID, "approve", strategy.Revision)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := store.ApplyGroupStrategy(ctx, "owner", requester.ID, strategy.ID, strategy.Proposal, 0)
	if err != nil || policy.Revision != 1 {
		t.Fatalf("apply strategy: %+v %v", policy, err)
	}
	var historyID string
	if err = store.db.QueryRowContext(ctx, "SELECT id FROM group_strategy_history WHERE group_id=? AND operation='apply'", requester.ID).Scan(&historyID); err != nil {
		t.Fatal(err)
	}
	policy, err = store.RollbackGroupStrategy(ctx, "owner", requester.ID, historyID, policy.Revision)
	if err != nil || policy.Revision != 2 || policy.PolicyText != "" {
		t.Fatalf("rollback strategy: %+v %v", policy, err)
	}

	capability, err := store.CreateGroupCapability(ctx, "owner", provider.ID, "test-review", "Can independently review bounded test evidence", "Requires an approved Artifact and a scoped request")
	if err != nil {
		t.Fatal(err)
	}
	found, err := store.DiscoverGroupCapabilities(ctx, "owner", requester.ID, "test-review", 20)
	if err != nil || len(found) != 1 || found[0].ID != capability.ID {
		t.Fatalf("capability discovery: %+v %v", found, err)
	}
	request, err := store.CreateCrossGroupRequest(ctx, "owner", requester.ID, capability.ID, "Review this result", "Please review the bounded test evidence.", "")
	if err != nil {
		t.Fatal(err)
	}
	request, err = store.ReviewCrossGroupRequest(ctx, "owner", request.ID, "accepted", request.Revision)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, _, err = store.SendMessage(ctx, "owner", provider.MainConversationID, "p2-artifact", "Create a provider source run", []string{leader.ID}); err != nil {
		t.Fatal(err)
	}
	providerRun := claimNative(t, store)
	stamp := now()
	artifactID := id()
	if _, err = store.db.ExecContext(ctx, `INSERT INTO artifacts(id,owner_id,group_id,source_run_id,kind,title,summary,status,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, artifactID, "owner", provider.ID, providerRun.ID, "report", "Approved review report", "Provider result", "approved", 1, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	exchange, err := store.OfferCrossGroupExchange(ctx, "owner", request.ID, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	exchange, err = store.ReviewCrossGroupExchange(ctx, "owner", exchange.ID, "accepted", exchange.Revision)
	if err != nil || exchange.Status != "accepted" {
		t.Fatalf("exchange acceptance: %+v %v", exchange, err)
	}
	if _, err = store.ReviewCrossGroupExchange(ctx, "owner", exchange.ID, "accepted", exchange.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("exchange replay accepted: %v", err)
	}
	completedRequest, err := store.CrossGroupRequest(ctx, "owner", request.ID)
	if err != nil || completedRequest.Status != "completed" {
		t.Fatalf("request completion: %+v %v", completedRequest, err)
	}
	if _, err = store.RevokeGroupCapability(ctx, "owner", capability.ID, capability.Revision); err != nil {
		t.Fatal(err)
	}
	if found, err = store.DiscoverGroupCapabilities(ctx, "owner", requester.ID, "test-review", 20); err != nil || len(found) != 0 {
		t.Fatalf("revoked capability discovered: %+v %v", found, err)
	}
}
