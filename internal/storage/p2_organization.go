package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

type GroupCharter struct {
	GroupID             string   `json:"group_id"`
	OwnerID             string   `json:"owner_id"`
	Revision            int64    `json:"revision"`
	DecisionRules       []string `json:"decision_rules"`
	QualityRequirements []string `json:"quality_requirements"`
	BudgetPolicy        string   `json:"budget_policy"`
	Boundaries          []string `json:"boundaries"`
	UpdatedBy           string   `json:"updated_by"`
	CreatedAt           string   `json:"created_at"`
	UpdatedAt           string   `json:"updated_at"`
}

type GroupCharterSpec struct {
	DecisionRules       []string
	QualityRequirements []string
	BudgetPolicy        string
	Boundaries          []string
}

type GroupProposal struct {
	ID            string `json:"id"`
	OwnerID       string `json:"owner_id"`
	GroupID       string `json:"group_id"`
	Title         string `json:"title"`
	Body          string `json:"body"`
	Status        string `json:"status"`
	Revision      int64  `json:"revision"`
	Decision      string `json:"decision"`
	DecisionBasis string `json:"decision_basis"`
	SourceRunID   string `json:"source_run_id"`
	AuthorAgentID string `json:"author_agent_id"`
	ExpiresAt     string `json:"expires_at"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

type ProposalOpinion struct {
	ID         string `json:"id"`
	OwnerID    string `json:"owner_id"`
	ProposalID string `json:"proposal_id"`
	AgentID    string `json:"agent_id"`
	Position   string `json:"position"`
	Comment    string `json:"comment"`
	CreatedAt  string `json:"created_at"`
}

type GroupCapability struct {
	ID          string `json:"id"`
	OwnerID     string `json:"owner_id"`
	GroupID     string `json:"group_id"`
	Tag         string `json:"tag"`
	Description string `json:"description"`
	Constraints string `json:"constraints"`
	Status      string `json:"status"`
	Revision    int64  `json:"revision"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type CrossGroupRequest struct {
	ID               string `json:"id"`
	OwnerID          string `json:"owner_id"`
	RequesterGroupID string `json:"requester_group_id"`
	ProviderGroupID  string `json:"provider_group_id"`
	CapabilityID     string `json:"capability_id"`
	Title            string `json:"title"`
	RequestText      string `json:"request_text"`
	Status           string `json:"status"`
	Revision         int64  `json:"revision"`
	SourceRunID      string `json:"source_run_id"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

type CrossGroupExchange struct {
	ID            string `json:"id"`
	OwnerID       string `json:"owner_id"`
	RequestID     string `json:"request_id"`
	SourceGroupID string `json:"source_group_id"`
	TargetGroupID string `json:"target_group_id"`
	ArtifactID    string `json:"artifact_id"`
	Status        string `json:"status"`
	Revision      int64  `json:"revision"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

type GroupStrategyPolicy struct {
	GroupID    string `json:"group_id"`
	OwnerID    string `json:"owner_id"`
	ProposalID string `json:"proposal_id"`
	PolicyText string `json:"policy_text"`
	Revision   int64  `json:"revision"`
	UpdatedAt  string `json:"updated_at"`
}

type P2StrategyHistory struct {
	ID         string `json:"id"`
	OwnerID    string `json:"owner_id"`
	GroupID    string `json:"group_id"`
	ProposalID string `json:"proposal_id"`
	Operation  string `json:"operation"`
	BeforeText string `json:"before_text"`
	AfterText  string `json:"after_text"`
	Revision   int64  `json:"revision"`
	CreatedAt  string `json:"created_at"`
}

const charterColumns = "group_id,owner_id,revision,decision_rules_json,quality_requirements_json,budget_policy,boundaries_json,updated_by,created_at,updated_at"
const proposalColumns = "id,owner_id,group_id,title,body,status,revision,decision,decision_basis,source_run_id,author_agent_id,expires_at,created_at,updated_at"
const opinionColumns = "id,owner_id,proposal_id,agent_id,position,comment,created_at"
const capabilityColumns = "id,owner_id,group_id,tag,description,constraints_text,status,revision,created_at,updated_at"
const crossRequestColumns = "id,owner_id,requester_group_id,provider_group_id,capability_id,title,request_text,status,revision,source_run_id,created_at,updated_at"
const exchangeColumns = "id,owner_id,request_id,source_group_id,target_group_id,artifact_id,status,revision,created_at,updated_at"
const strategyPolicyColumns = "group_id,owner_id,proposal_id,policy_text,revision,updated_at"
const strategyHistoryColumns = "id,owner_id,group_id,proposal_id,operation,before_text,after_text,revision,created_at"

func p2Text(value string, max int, required bool) bool {
	return utf8.ValidString(value) && len(value) <= max && !strings.ContainsAny(value, "\x00\r") && (!required || strings.TrimSpace(value) != "")
}

func p2List(values []string, maxItems, itemMax int) ([]string, error) {
	if len(values) > maxItems {
		return nil, ErrConflict
	}
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !p2Text(value, itemMax, true) || seen[value] {
			return nil, ErrConflict
		}
		seen[value] = true
		out = append(out, value)
	}
	return out, nil
}

func p2JSONList(values []string, maxItems, itemMax int) (string, []string, error) {
	clean, err := p2List(values, maxItems, itemMax)
	if err != nil {
		return "", nil, err
	}
	data, err := json.Marshal(clean)
	return string(data), clean, err
}

func scanCharter(row interface{ Scan(...any) error }) (GroupCharter, error) {
	var item GroupCharter
	var rules, quality, boundaries string
	if err := row.Scan(&item.GroupID, &item.OwnerID, &item.Revision, &rules, &quality, &item.BudgetPolicy, &boundaries, &item.UpdatedBy, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return item, mapped(err)
	}
	if err := json.Unmarshal([]byte(rules), &item.DecisionRules); err != nil {
		return item, err
	}
	if err := json.Unmarshal([]byte(quality), &item.QualityRequirements); err != nil {
		return item, err
	}
	if err := json.Unmarshal([]byte(boundaries), &item.Boundaries); err != nil {
		return item, err
	}
	return item, nil
}

func scanProposal(row interface{ Scan(...any) error }) (GroupProposal, error) {
	var item GroupProposal
	err := row.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.Title, &item.Body, &item.Status, &item.Revision, &item.Decision, &item.DecisionBasis, &item.SourceRunID, &item.AuthorAgentID, &item.ExpiresAt, &item.CreatedAt, &item.UpdatedAt)
	return item, mapped(err)
}

func scanOpinion(row interface{ Scan(...any) error }) (ProposalOpinion, error) {
	var item ProposalOpinion
	err := row.Scan(&item.ID, &item.OwnerID, &item.ProposalID, &item.AgentID, &item.Position, &item.Comment, &item.CreatedAt)
	return item, mapped(err)
}

func scanCapability(row interface{ Scan(...any) error }) (GroupCapability, error) {
	var item GroupCapability
	err := row.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.Tag, &item.Description, &item.Constraints, &item.Status, &item.Revision, &item.CreatedAt, &item.UpdatedAt)
	return item, mapped(err)
}

func scanCrossRequest(row interface{ Scan(...any) error }) (CrossGroupRequest, error) {
	var item CrossGroupRequest
	err := row.Scan(&item.ID, &item.OwnerID, &item.RequesterGroupID, &item.ProviderGroupID, &item.CapabilityID, &item.Title, &item.RequestText, &item.Status, &item.Revision, &item.SourceRunID, &item.CreatedAt, &item.UpdatedAt)
	return item, mapped(err)
}

func scanExchange(row interface{ Scan(...any) error }) (CrossGroupExchange, error) {
	var item CrossGroupExchange
	err := row.Scan(&item.ID, &item.OwnerID, &item.RequestID, &item.SourceGroupID, &item.TargetGroupID, &item.ArtifactID, &item.Status, &item.Revision, &item.CreatedAt, &item.UpdatedAt)
	return item, mapped(err)
}

func scanStrategyPolicy(row interface{ Scan(...any) error }) (GroupStrategyPolicy, error) {
	var item GroupStrategyPolicy
	err := row.Scan(&item.GroupID, &item.OwnerID, &item.ProposalID, &item.PolicyText, &item.Revision, &item.UpdatedAt)
	return item, mapped(err)
}

func groupOwnerTx(ctx context.Context, tx *sql.Tx, owner, groupID string) error {
	var value string
	if err := tx.QueryRowContext(ctx, "SELECT owner_id FROM groups WHERE id=?", groupID).Scan(&value); err != nil {
		return mapped(err)
	}
	if value != owner {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GroupCharter(ctx context.Context, owner, groupID string) (GroupCharter, error) {
	return scanCharter(s.db.QueryRowContext(ctx, "SELECT "+charterColumns+" FROM group_charters WHERE owner_id=? AND group_id=?", owner, groupID))
}

func (s *Store) UpsertGroupCharter(ctx context.Context, owner, groupID string, expectedRevision int64, spec GroupCharterSpec, updatedBy string) (GroupCharter, error) {
	rulesJSON, rules, err := p2JSONList(spec.DecisionRules, 32, 500)
	if err != nil {
		return GroupCharter{}, err
	}
	qualityJSON, quality, err := p2JSONList(spec.QualityRequirements, 32, 500)
	if err != nil {
		return GroupCharter{}, err
	}
	boundariesJSON, boundaries, err := p2JSONList(spec.Boundaries, 32, 500)
	if err != nil {
		return GroupCharter{}, err
	}
	if !p2Text(spec.BudgetPolicy, 2000, false) || !p2Text(updatedBy, 100, false) {
		return GroupCharter{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupCharter{}, err
	}
	defer tx.Rollback()
	if err = groupOwnerTx(ctx, tx, owner, groupID); err != nil {
		return GroupCharter{}, err
	}
	stamp := now()
	current, scanErr := scanCharter(tx.QueryRowContext(ctx, "SELECT "+charterColumns+" FROM group_charters WHERE group_id=? AND owner_id=?", groupID, owner))
	if scanErr != nil && !errors.Is(scanErr, ErrNotFound) {
		return GroupCharter{}, scanErr
	}
	if scanErr == nil {
		if expectedRevision != current.Revision {
			return GroupCharter{}, ErrConflict
		}
		current.Revision++
		current.DecisionRules = rules
		current.QualityRequirements = quality
		current.BudgetPolicy = spec.BudgetPolicy
		current.Boundaries = boundaries
		current.UpdatedBy = updatedBy
		current.UpdatedAt = stamp
		if _, err = tx.ExecContext(ctx, "UPDATE group_charters SET revision=?,decision_rules_json=?,quality_requirements_json=?,budget_policy=?,boundaries_json=?,updated_by=?,updated_at=? WHERE group_id=? AND revision=?", current.Revision, rulesJSON, qualityJSON, spec.BudgetPolicy, boundariesJSON, updatedBy, stamp, groupID, expectedRevision); err != nil {
			return GroupCharter{}, mappedConstraint(err)
		}
	} else {
		if expectedRevision != 0 {
			return GroupCharter{}, ErrConflict
		}
		current = GroupCharter{GroupID: groupID, OwnerID: owner, Revision: 1, DecisionRules: rules, QualityRequirements: quality, BudgetPolicy: spec.BudgetPolicy, Boundaries: boundaries, UpdatedBy: updatedBy, CreatedAt: stamp, UpdatedAt: stamp}
		if _, err = tx.ExecContext(ctx, "INSERT INTO group_charters("+charterColumns+") VALUES(?,?,?,?,?,?,?,?,?,?)", current.GroupID, owner, 1, rulesJSON, qualityJSON, spec.BudgetPolicy, boundariesJSON, updatedBy, stamp, stamp); err != nil {
			return GroupCharter{}, mappedConstraint(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return GroupCharter{}, err
	}
	return current, nil
}

func (s *Store) CreateGroupProposal(ctx context.Context, owner, groupID, title, body, sourceRunID, authorAgentID, expiresAt string) (GroupProposal, error) {
	if !p2Text(title, 200, true) || !p2Text(body, 16000, true) || !p2Text(sourceRunID, 100, false) || !p2Text(authorAgentID, 100, false) || !p2Text(expiresAt, 64, false) {
		return GroupProposal{}, ErrConflict
	}
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return GroupProposal{}, err
	}
	if sourceRunID != "" {
		var count int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM runs r JOIN groups g ON g.id=r.group_id WHERE r.id=? AND r.group_id=? AND g.owner_id=?", sourceRunID, groupID, owner).Scan(&count); err != nil || count != 1 {
			if err != nil {
				return GroupProposal{}, err
			}
			return GroupProposal{}, ErrNotFound
		}
	}
	if authorAgentID != "" {
		var count int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM memberships m JOIN agents a ON a.id=m.agent_id WHERE m.group_id=? AND m.agent_id=? AND a.owner_id=? AND a.archived=0", groupID, authorAgentID, owner).Scan(&count); err != nil || count != 1 {
			if err != nil {
				return GroupProposal{}, err
			}
			return GroupProposal{}, ErrNotFound
		}
	}
	stamp := now()
	item := GroupProposal{ID: id(), OwnerID: owner, GroupID: groupID, Title: strings.TrimSpace(title), Body: body, Status: "draft", Revision: 1, SourceRunID: sourceRunID, AuthorAgentID: authorAgentID, ExpiresAt: expiresAt, CreatedAt: stamp, UpdatedAt: stamp}
	_, err := s.db.ExecContext(ctx, "INSERT INTO group_proposals("+proposalColumns+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", item.ID, owner, groupID, item.Title, item.Body, item.Status, 1, "", "", sourceRunID, authorAgentID, expiresAt, stamp, stamp)
	return item, mappedConstraint(err)
}

func (s *Store) GroupProposal(ctx context.Context, owner, proposalID string) (GroupProposal, error) {
	return scanProposal(s.db.QueryRowContext(ctx, "SELECT "+proposalColumns+" FROM group_proposals WHERE owner_id=? AND id=?", owner, proposalID))
}

func (s *Store) GroupProposals(ctx context.Context, owner, groupID string, limit int) ([]GroupProposal, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+proposalColumns+" FROM group_proposals WHERE owner_id=? AND group_id=? ORDER BY updated_at DESC,id LIMIT ?", owner, groupID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupProposal{}
	for rows.Next() {
		item, scanErr := scanProposal(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) TransitionGroupProposal(ctx context.Context, owner, proposalID, status, decision, basis string, expectedRevision int64) (GroupProposal, error) {
	if status != "open" && status != "accepted" && status != "rejected" && status != "expired" {
		return GroupProposal{}, ErrConflict
	}
	if !p2Text(decision, 200, false) || !p2Text(basis, 4000, false) {
		return GroupProposal{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupProposal{}, err
	}
	defer tx.Rollback()
	item, err := scanProposal(tx.QueryRowContext(ctx, "SELECT "+proposalColumns+" FROM group_proposals WHERE owner_id=? AND id=?", owner, proposalID))
	if err != nil {
		return item, err
	}
	if item.Revision != expectedRevision || (status == "open" && item.Status != "draft") || ((status == "accepted" || status == "rejected" || status == "expired") && item.Status != "open") {
		return item, ErrConflict
	}
	item.Status = status
	item.Revision++
	item.Decision = decision
	item.DecisionBasis = basis
	item.UpdatedAt = now()
	if _, err = tx.ExecContext(ctx, "UPDATE group_proposals SET status=?,revision=?,decision=?,decision_basis=?,updated_at=? WHERE id=? AND owner_id=? AND revision=?", item.Status, item.Revision, item.Decision, item.DecisionBasis, item.UpdatedAt, item.ID, owner, expectedRevision); err != nil {
		return item, mappedConstraint(err)
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) AddProposalOpinion(ctx context.Context, owner, proposalID, agentID, position, comment string) (ProposalOpinion, error) {
	if position != "support" && position != "oppose" && position != "abstain" || !p2Text(comment, 4000, false) {
		return ProposalOpinion{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ProposalOpinion{}, err
	}
	defer tx.Rollback()
	var groupID, status string
	if err = tx.QueryRowContext(ctx, "SELECT group_id,status FROM group_proposals WHERE id=? AND owner_id=?", proposalID, owner).Scan(&groupID, &status); err != nil {
		return ProposalOpinion{}, mapped(err)
	}
	if status != "draft" && status != "open" {
		return ProposalOpinion{}, ErrConflict
	}
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM memberships m JOIN agents a ON a.id=m.agent_id WHERE m.group_id=? AND m.agent_id=? AND a.owner_id=? AND a.archived=0", groupID, agentID, owner).Scan(&exists); err != nil {
		return ProposalOpinion{}, err
	}
	if exists != 1 {
		return ProposalOpinion{}, ErrNotFound
	}
	stamp := now()
	item := ProposalOpinion{ID: id(), OwnerID: owner, ProposalID: proposalID, AgentID: agentID, Position: position, Comment: comment, CreatedAt: stamp}
	if _, err = tx.ExecContext(ctx, "INSERT INTO proposal_opinions(id,owner_id,proposal_id,agent_id,position,comment,created_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(proposal_id,agent_id) DO UPDATE SET position=excluded.position,comment=excluded.comment,created_at=excluded.created_at", item.ID, owner, proposalID, agentID, position, comment, stamp); err != nil {
		return ProposalOpinion{}, mappedConstraint(err)
	}
	item, err = scanOpinion(tx.QueryRowContext(ctx, "SELECT "+opinionColumns+" FROM proposal_opinions WHERE owner_id=? AND proposal_id=? AND agent_id=?", owner, proposalID, agentID))
	if err != nil {
		return ProposalOpinion{}, err
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) ProposalOpinions(ctx context.Context, owner, proposalID string) ([]ProposalOpinion, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+opinionColumns+" FROM proposal_opinions WHERE owner_id=? AND proposal_id=? ORDER BY created_at,id", owner, proposalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ProposalOpinion{}
	for rows.Next() {
		item, scanErr := scanOpinion(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) CreateGroupCapability(ctx context.Context, owner, groupID, tag, description, constraints string) (GroupCapability, error) {
	if !p2Text(tag, 100, true) || !p2Text(description, 2000, true) || !p2Text(constraints, 2000, false) {
		return GroupCapability{}, ErrConflict
	}
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return GroupCapability{}, err
	}
	stamp := now()
	item := GroupCapability{ID: id(), OwnerID: owner, GroupID: groupID, Tag: strings.TrimSpace(tag), Description: description, Constraints: constraints, Status: "active", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
	_, err := s.db.ExecContext(ctx, "INSERT INTO group_capabilities("+capabilityColumns+") VALUES(?,?,?,?,?,?,?,?,?,?)", item.ID, owner, groupID, item.Tag, description, constraints, item.Status, 1, stamp, stamp)
	return item, mappedConstraint(err)
}

func (s *Store) GroupCapabilities(ctx context.Context, owner, groupID string, limit int) ([]GroupCapability, error) {
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+capabilityColumns+" FROM group_capabilities WHERE owner_id=? AND group_id=? ORDER BY tag,id LIMIT ?", owner, groupID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupCapability{}
	for rows.Next() {
		item, scanErr := scanCapability(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) DiscoverGroupCapabilities(ctx context.Context, owner, requesterGroupID, tag string, limit int) ([]GroupCapability, error) {
	if _, err := s.Group(ctx, owner, requesterGroupID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	query := "SELECT " + capabilityColumns + " FROM group_capabilities WHERE owner_id=? AND status='active' AND group_id<>?"
	args := []any{owner, requesterGroupID}
	if strings.TrimSpace(tag) != "" {
		query += " AND tag=?"
		args = append(args, strings.TrimSpace(tag))
	}
	query += " ORDER BY tag,group_id,id LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupCapability{}
	for rows.Next() {
		item, scanErr := scanCapability(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) RevokeGroupCapability(ctx context.Context, owner, capabilityID string, expectedRevision int64) (GroupCapability, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupCapability{}, err
	}
	defer tx.Rollback()
	item, err := scanCapability(tx.QueryRowContext(ctx, "SELECT "+capabilityColumns+" FROM group_capabilities WHERE owner_id=? AND id=?", owner, capabilityID))
	if err != nil {
		return item, err
	}
	if item.Status != "active" || item.Revision != expectedRevision {
		return item, ErrConflict
	}
	item.Status = "revoked"
	item.Revision++
	item.UpdatedAt = now()
	if _, err = tx.ExecContext(ctx, "UPDATE group_capabilities SET status='revoked',revision=?,updated_at=? WHERE id=? AND owner_id=? AND revision=?", item.Revision, item.UpdatedAt, item.ID, owner, expectedRevision); err != nil {
		return item, mappedConstraint(err)
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) CreateCrossGroupRequest(ctx context.Context, owner, requesterGroupID, capabilityID, title, requestText, sourceRunID string) (CrossGroupRequest, error) {
	if !p2Text(title, 200, true) || !p2Text(requestText, 8000, true) || !p2Text(sourceRunID, 100, false) {
		return CrossGroupRequest{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CrossGroupRequest{}, err
	}
	defer tx.Rollback()
	if err = groupOwnerTx(ctx, tx, owner, requesterGroupID); err != nil {
		return CrossGroupRequest{}, err
	}
	var providerGroupID, capStatus string
	if err = tx.QueryRowContext(ctx, "SELECT group_id,status FROM group_capabilities WHERE id=? AND owner_id=?", capabilityID, owner).Scan(&providerGroupID, &capStatus); err != nil {
		return CrossGroupRequest{}, mapped(err)
	}
	if capStatus != "active" || providerGroupID == requesterGroupID {
		return CrossGroupRequest{}, ErrConflict
	}
	if sourceRunID != "" {
		var runGroup string
		if err = tx.QueryRowContext(ctx, "SELECT group_id FROM runs WHERE id=? AND agent_id IN (SELECT agent_id FROM memberships WHERE group_id=?)", sourceRunID, requesterGroupID).Scan(&runGroup); err != nil || runGroup != requesterGroupID {
			return CrossGroupRequest{}, ErrConflict
		}
	}
	stamp := now()
	item := CrossGroupRequest{ID: id(), OwnerID: owner, RequesterGroupID: requesterGroupID, ProviderGroupID: providerGroupID, CapabilityID: capabilityID, Title: strings.TrimSpace(title), RequestText: requestText, Status: "proposed", Revision: 1, SourceRunID: sourceRunID, CreatedAt: stamp, UpdatedAt: stamp}
	if _, err = tx.ExecContext(ctx, "INSERT INTO cross_group_requests("+crossRequestColumns+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", item.ID, owner, requesterGroupID, providerGroupID, capabilityID, item.Title, requestText, item.Status, 1, sourceRunID, stamp, stamp); err != nil {
		return item, mappedConstraint(err)
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) CrossGroupRequest(ctx context.Context, owner, requestID string) (CrossGroupRequest, error) {
	return scanCrossRequest(s.db.QueryRowContext(ctx, "SELECT "+crossRequestColumns+" FROM cross_group_requests WHERE owner_id=? AND id=?", owner, requestID))
}

func (s *Store) CrossGroupRequests(ctx context.Context, owner, groupID string, limit int) ([]CrossGroupRequest, error) {
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+crossRequestColumns+" FROM cross_group_requests WHERE owner_id=? AND (requester_group_id=? OR provider_group_id=?) ORDER BY updated_at DESC,id LIMIT ?", owner, groupID, groupID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CrossGroupRequest{}
	for rows.Next() {
		item, scanErr := scanCrossRequest(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) ReviewCrossGroupRequest(ctx context.Context, owner, requestID, status string, expectedRevision int64) (CrossGroupRequest, error) {
	if status != "accepted" && status != "rejected" {
		return CrossGroupRequest{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CrossGroupRequest{}, err
	}
	defer tx.Rollback()
	item, err := scanCrossRequest(tx.QueryRowContext(ctx, "SELECT "+crossRequestColumns+" FROM cross_group_requests WHERE owner_id=? AND id=?", owner, requestID))
	if err != nil {
		return item, err
	}
	if item.Status != "proposed" || item.Revision != expectedRevision {
		return item, ErrConflict
	}
	item.Status = status
	item.Revision++
	item.UpdatedAt = now()
	if _, err = tx.ExecContext(ctx, "UPDATE cross_group_requests SET status=?,revision=?,updated_at=? WHERE owner_id=? AND id=? AND revision=?", status, item.Revision, item.UpdatedAt, owner, requestID, expectedRevision); err != nil {
		return item, mappedConstraint(err)
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) OfferCrossGroupExchange(ctx context.Context, owner, requestID, artifactID string) (CrossGroupExchange, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CrossGroupExchange{}, err
	}
	defer tx.Rollback()
	var request CrossGroupRequest
	if request, err = scanCrossRequest(tx.QueryRowContext(ctx, "SELECT "+crossRequestColumns+" FROM cross_group_requests WHERE owner_id=? AND id=?", owner, requestID)); err != nil {
		return CrossGroupExchange{}, err
	}
	if request.Status != "accepted" {
		return CrossGroupExchange{}, ErrConflict
	}
	var artifactGroup, artifactStatus, artifactOwner string
	if err = tx.QueryRowContext(ctx, "SELECT group_id,status,owner_id FROM artifacts WHERE id=?", artifactID).Scan(&artifactGroup, &artifactStatus, &artifactOwner); err != nil {
		return CrossGroupExchange{}, mapped(err)
	}
	if artifactOwner != owner || artifactGroup != request.ProviderGroupID || artifactStatus != "approved" {
		return CrossGroupExchange{}, ErrConflict
	}
	stamp := now()
	item := CrossGroupExchange{ID: id(), OwnerID: owner, RequestID: requestID, SourceGroupID: request.ProviderGroupID, TargetGroupID: request.RequesterGroupID, ArtifactID: artifactID, Status: "offered", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
	if _, err = tx.ExecContext(ctx, "INSERT INTO cross_group_exchanges("+exchangeColumns+") VALUES(?,?,?,?,?,?,?,?,?,?)", item.ID, owner, requestID, item.SourceGroupID, item.TargetGroupID, artifactID, item.Status, 1, stamp, stamp); err != nil {
		return item, mappedConstraint(err)
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) CrossGroupExchanges(ctx context.Context, owner, groupID string, limit int) ([]CrossGroupExchange, error) {
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+exchangeColumns+" FROM cross_group_exchanges WHERE owner_id=? AND (source_group_id=? OR target_group_id=?) ORDER BY updated_at DESC,id LIMIT ?", owner, groupID, groupID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CrossGroupExchange{}
	for rows.Next() {
		item, scanErr := scanExchange(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) ReviewCrossGroupExchange(ctx context.Context, owner, exchangeID, status string, expectedRevision int64) (CrossGroupExchange, error) {
	if status != "accepted" && status != "rejected" && status != "revoked" {
		return CrossGroupExchange{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CrossGroupExchange{}, err
	}
	defer tx.Rollback()
	item, err := scanExchange(tx.QueryRowContext(ctx, "SELECT "+exchangeColumns+" FROM cross_group_exchanges WHERE owner_id=? AND id=?", owner, exchangeID))
	if err != nil {
		return item, err
	}
	if item.Status != "offered" && !(status == "revoked" && item.Status == "accepted") || item.Revision != expectedRevision {
		return item, ErrConflict
	}
	item.Status = status
	item.Revision++
	item.UpdatedAt = now()
	if _, err = tx.ExecContext(ctx, "UPDATE cross_group_exchanges SET status=?,revision=?,updated_at=? WHERE owner_id=? AND id=? AND revision=?", status, item.Revision, item.UpdatedAt, owner, exchangeID, expectedRevision); err != nil {
		return item, mappedConstraint(err)
	}
	if status == "accepted" {
		if _, err = tx.ExecContext(ctx, "UPDATE cross_group_requests SET status='completed',revision=revision+1,updated_at=? WHERE owner_id=? AND id=? AND status='accepted'", item.UpdatedAt, owner, item.RequestID); err != nil {
			return item, mappedConstraint(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) ApplyGroupStrategy(ctx context.Context, owner, groupID, proposalID, policyText string, expectedRevision int64) (GroupStrategyPolicy, error) {
	if !p2Text(policyText, 16000, true) {
		return GroupStrategyPolicy{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupStrategyPolicy{}, err
	}
	defer tx.Rollback()
	if err = groupOwnerTx(ctx, tx, owner, groupID); err != nil {
		return GroupStrategyPolicy{}, err
	}
	var proposalGroup, proposalStatus string
	if err = tx.QueryRowContext(ctx, "SELECT group_id,status FROM strategy_proposals WHERE id=? AND owner_id=?", proposalID, owner).Scan(&proposalGroup, &proposalStatus); err != nil {
		return GroupStrategyPolicy{}, mapped(err)
	}
	if proposalGroup != groupID || proposalStatus != "approved" {
		return GroupStrategyPolicy{}, ErrConflict
	}
	current, currentErr := scanStrategyPolicy(tx.QueryRowContext(ctx, "SELECT "+strategyPolicyColumns+" FROM group_strategy_policy WHERE group_id=? AND owner_id=?", groupID, owner))
	if currentErr != nil && !errors.Is(currentErr, ErrNotFound) {
		return current, currentErr
	}
	if currentErr == nil && current.Revision != expectedRevision {
		return current, ErrConflict
	}
	if currentErr != nil && expectedRevision != 0 {
		return current, ErrConflict
	}
	before := ""
	nextRevision := int64(1)
	if currentErr == nil {
		before = current.PolicyText
		nextRevision = current.Revision + 1
	}
	stamp := now()
	historyID := id()
	if _, err = tx.ExecContext(ctx, "INSERT INTO group_strategy_history(id,owner_id,group_id,proposal_id,operation,before_text,after_text,revision,created_at) VALUES(?,?,?,?,?,?,?,?,?)", historyID, owner, groupID, proposalID, "apply", before, policyText, nextRevision, stamp); err != nil {
		return current, err
	}
	if currentErr == nil {
		_, err = tx.ExecContext(ctx, "UPDATE group_strategy_policy SET proposal_id=?,policy_text=?,revision=?,updated_at=? WHERE group_id=? AND revision=?", proposalID, policyText, nextRevision, stamp, groupID, expectedRevision)
	} else {
		_, err = tx.ExecContext(ctx, "INSERT INTO group_strategy_policy(group_id,owner_id,proposal_id,policy_text,revision,updated_at) VALUES(?,?,?,?,?,?)", groupID, owner, proposalID, policyText, nextRevision, stamp)
	}
	if err != nil {
		return current, mappedConstraint(err)
	}
	if err = tx.Commit(); err != nil {
		return current, err
	}
	return GroupStrategyPolicy{GroupID: groupID, OwnerID: owner, ProposalID: proposalID, PolicyText: policyText, Revision: nextRevision, UpdatedAt: stamp}, nil
}

func (s *Store) RollbackGroupStrategy(ctx context.Context, owner, groupID, historyID string, expectedRevision int64) (GroupStrategyPolicy, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupStrategyPolicy{}, err
	}
	defer tx.Rollback()
	current, err := scanStrategyPolicy(tx.QueryRowContext(ctx, "SELECT "+strategyPolicyColumns+" FROM group_strategy_policy WHERE group_id=? AND owner_id=?", groupID, owner))
	if err != nil {
		return current, err
	}
	if current.Revision != expectedRevision {
		return current, ErrConflict
	}
	var proposalID, beforeText, operation string
	var historyRevision int64
	if err = tx.QueryRowContext(ctx, "SELECT proposal_id,before_text,operation,revision FROM group_strategy_history WHERE id=? AND owner_id=? AND group_id=?", historyID, owner, groupID).Scan(&proposalID, &beforeText, &operation, &historyRevision); err != nil {
		return current, mapped(err)
	}
	if operation != "apply" || historyRevision > expectedRevision {
		return current, ErrConflict
	}
	next := current.Revision + 1
	stamp := now()
	if _, err = tx.ExecContext(ctx, "INSERT INTO group_strategy_history(id,owner_id,group_id,proposal_id,operation,before_text,after_text,revision,created_at) VALUES(?,?,?,?,?,?,?,?,?)", id(), owner, groupID, proposalID, "rollback", current.PolicyText, beforeText, next, stamp); err != nil {
		return current, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE group_strategy_policy SET policy_text=?,revision=?,updated_at=? WHERE group_id=? AND owner_id=? AND revision=?", beforeText, next, stamp, groupID, owner, expectedRevision); err != nil {
		return current, mappedConstraint(err)
	}
	if err = tx.Commit(); err != nil {
		return current, err
	}
	current.PolicyText = beforeText
	current.Revision = next
	current.UpdatedAt = stamp
	return current, nil
}

func (s *Store) GroupStrategyPolicy(ctx context.Context, owner, groupID string) (GroupStrategyPolicy, error) {
	return scanStrategyPolicy(s.db.QueryRowContext(ctx, "SELECT "+strategyPolicyColumns+" FROM group_strategy_policy WHERE owner_id=? AND group_id=?", owner, groupID))
}

func (s *Store) GroupStrategyHistory(ctx context.Context, owner, groupID string, limit int) ([]P2StrategyHistory, error) {
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+strategyHistoryColumns+" FROM group_strategy_history WHERE owner_id=? AND group_id=? ORDER BY revision DESC,id DESC LIMIT ?", owner, groupID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []P2StrategyHistory{}
	for rows.Next() {
		var item P2StrategyHistory
		if err = rows.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.ProposalID, &item.Operation, &item.BeforeText, &item.AfterText, &item.Revision, &item.CreatedAt); err != nil {
			return nil, mapped(err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
