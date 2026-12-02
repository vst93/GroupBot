package api

import (
	"net/http"

	"groupbot/internal/storage"
)

func (a *API) groupCharter(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	item, err := a.service.Store.GroupCharter(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}

func (a *API) setGroupCharter(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		ExpectedRevision    int64    `json:"expected_revision"`
		DecisionRules       []string `json:"decision_rules"`
		QualityRequirements []string `json:"quality_requirements"`
		BudgetPolicy        string   `json:"budget_policy"`
		Boundaries          []string `json:"boundaries"`
		UpdatedBy           string   `json:"updated_by"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.UpsertGroupCharter(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision, storage.GroupCharterSpec{DecisionRules: body.DecisionRules, QualityRequirements: body.QualityRequirements, BudgetPolicy: body.BudgetPolicy, Boundaries: body.Boundaries}, body.UpdatedBy)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) groupProposals(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	if r.Method == http.MethodGet {
		_, limit, ok := page(w, r)
		if !ok {
			return
		}
		items, err := a.service.Store.GroupProposals(r.Context(), owner, r.PathValue("id"), limit)
		if err != nil {
			failure(w, err)
			return
		}
		write(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	var body struct {
		Title         string `json:"title"`
		Body          string `json:"body"`
		SourceRunID   string `json:"source_run_id"`
		AuthorAgentID string `json:"author_agent_id"`
		ExpiresAt     string `json:"expires_at"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CreateGroupProposal(r.Context(), owner, r.PathValue("id"), body.Title, body.Body, body.SourceRunID, body.AuthorAgentID, body.ExpiresAt)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) transitionGroupProposal(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Status           string `json:"status"`
		Decision         string `json:"decision"`
		DecisionBasis    string `json:"decision_basis"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.TransitionGroupProposal(r.Context(), owner, r.PathValue("id"), body.Status, body.Decision, body.DecisionBasis, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) proposalOpinions(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	if r.Method == http.MethodGet {
		items, err := a.service.Store.ProposalOpinions(r.Context(), owner, r.PathValue("id"))
		if err != nil {
			failure(w, err)
			return
		}
		write(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	var body struct {
		AgentID  string `json:"agent_id"`
		Position string `json:"position"`
		Comment  string `json:"comment"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.AddProposalOpinion(r.Context(), owner, r.PathValue("id"), body.AgentID, body.Position, body.Comment)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) groupCapabilities(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	if r.Method == http.MethodGet {
		_, limit, ok := page(w, r)
		if !ok {
			return
		}
		items, err := a.service.Store.GroupCapabilities(r.Context(), owner, r.PathValue("id"), limit)
		if err != nil {
			failure(w, err)
			return
		}
		write(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	var body struct {
		Tag         string `json:"tag"`
		Description string `json:"description"`
		Constraints string `json:"constraints"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CreateGroupCapability(r.Context(), owner, r.PathValue("id"), body.Tag, body.Description, body.Constraints)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) discoverGroupCapabilities(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	_, limit, ok := page(w, r)
	if !ok {
		return
	}
	items, err := a.service.Store.DiscoverGroupCapabilities(r.Context(), owner, r.PathValue("id"), r.URL.Query().Get("tag"), limit)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) revokeGroupCapability(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.RevokeGroupCapability(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) crossGroupRequests(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	if r.Method == http.MethodGet {
		_, limit, ok := page(w, r)
		if !ok {
			return
		}
		items, err := a.service.Store.CrossGroupRequests(r.Context(), owner, r.PathValue("id"), limit)
		if err != nil {
			failure(w, err)
			return
		}
		write(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	var body struct {
		CapabilityID string `json:"capability_id"`
		Title        string `json:"title"`
		RequestText  string `json:"request_text"`
		SourceRunID  string `json:"source_run_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CreateCrossGroupRequest(r.Context(), owner, r.PathValue("id"), body.CapabilityID, body.Title, body.RequestText, body.SourceRunID)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) reviewCrossGroupRequest(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Status           string `json:"status"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.ReviewCrossGroupRequest(r.Context(), owner, r.PathValue("id"), body.Status, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) groupCrossGroupExchanges(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	_, limit, ok := page(w, r)
	if !ok {
		return
	}
	items, err := a.service.Store.CrossGroupExchanges(r.Context(), owner, r.PathValue("id"), limit)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) offerCrossGroupExchange(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		ArtifactID string `json:"artifact_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.OfferCrossGroupExchange(r.Context(), owner, r.PathValue("id"), body.ArtifactID)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) reviewCrossGroupExchange(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Status           string `json:"status"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.ReviewCrossGroupExchange(r.Context(), owner, r.PathValue("id"), body.Status, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) groupStrategyPolicy(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	item, err := a.service.Store.GroupStrategyPolicy(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}

func (a *API) groupStrategyHistory(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	_, limit, ok := page(w, r)
	if !ok {
		return
	}
	items, err := a.service.Store.GroupStrategyHistory(r.Context(), owner, r.PathValue("id"), limit)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) applyGroupStrategy(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		ProposalID       string `json:"proposal_id"`
		PolicyText       string `json:"policy_text"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.ApplyGroupStrategy(r.Context(), owner, r.PathValue("id"), body.ProposalID, body.PolicyText, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) rollbackGroupStrategy(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		HistoryID        string `json:"history_id"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.RollbackGroupStrategy(r.Context(), owner, r.PathValue("id"), body.HistoryID, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
