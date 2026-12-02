package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

func p2NativeTool(ctx context.Context, tx *sql.Tx, r Run, operation, operationID string, raw json.RawMessage) (any, string) {
	var args struct {
		Tag          string `json:"tag"`
		Title        string `json:"title"`
		Body         string `json:"body"`
		CapabilityID string `json:"capability_id"`
		RequestID    string `json:"request_id"`
		ArtifactID   string `json:"artifact_id"`
		Limit        int    `json:"limit"`
	}
	if json.Unmarshal(raw, &args) != nil {
		return nil, "invalid_tool_arguments"
	}
	if args.Limit < 1 || args.Limit > 20 {
		args.Limit = 8
	}
	var owner string
	if err := tx.QueryRowContext(ctx, "SELECT owner_id FROM groups WHERE id=?", r.GroupID).Scan(&owner); err != nil {
		return nil, mapToolError(err)
	}
	switch operation {
	case "get_charter":
		if string(raw) != "{}" {
			return nil, "invalid_tool_arguments"
		}
		item, err := scanCharter(tx.QueryRowContext(ctx, "SELECT "+charterColumns+" FROM group_charters WHERE owner_id=? AND group_id=?", owner, r.GroupID))
		if err != nil {
			return nil, mapToolError(err)
		}
		return item, ""
	case "discover_capabilities":
		if !p2Text(args.Tag, 100, false) {
			return nil, "invalid_tool_arguments"
		}
		query := "SELECT " + capabilityColumns + " FROM group_capabilities WHERE owner_id=? AND status='active' AND group_id<>?"
		values := []any{owner, r.GroupID}
		if strings.TrimSpace(args.Tag) != "" {
			query += " AND tag=?"
			values = append(values, strings.TrimSpace(args.Tag))
		}
		query += " ORDER BY tag,group_id,id LIMIT ?"
		values = append(values, args.Limit)
		rows, err := tx.QueryContext(ctx, query, values...)
		if err != nil {
			return nil, "storage_error"
		}
		defer rows.Close()
		items := []GroupCapability{}
		for rows.Next() {
			item, scanErr := scanCapability(rows)
			if scanErr != nil {
				return nil, "storage_error"
			}
			items = append(items, item)
		}
		if err = rows.Err(); err != nil {
			return nil, "storage_error"
		}
		return map[string]any{"items": items}, ""
	case "propose_organization_change":
		if !p2Text(args.Title, 200, true) || !p2Text(args.Body, 16000, true) {
			return nil, "invalid_tool_arguments"
		}
		stamp := now()
		item := GroupProposal{ID: id(), OwnerID: owner, GroupID: r.GroupID, Title: strings.TrimSpace(args.Title), Body: args.Body, Status: "draft", Revision: 1, SourceRunID: r.ID, AuthorAgentID: r.AgentID, CreatedAt: stamp, UpdatedAt: stamp}
		if _, err := tx.ExecContext(ctx, "INSERT INTO group_proposals("+proposalColumns+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", item.ID, owner, r.GroupID, item.Title, item.Body, item.Status, 1, "", "", r.ID, r.AgentID, "", stamp, stamp); err != nil {
			return nil, mapToolError(err)
		}
		return item, ""
	case "request_cross_group":
		if !p2Text(args.CapabilityID, 100, true) || !p2Text(args.Title, 200, true) || !p2Text(args.Body, 8000, true) {
			return nil, "invalid_tool_arguments"
		}
		var provider, status string
		if err := tx.QueryRowContext(ctx, "SELECT group_id,status FROM group_capabilities WHERE owner_id=? AND id=?", owner, args.CapabilityID).Scan(&provider, &status); err != nil {
			return nil, mapToolError(err)
		}
		if status != "active" || provider == r.GroupID {
			return nil, "capability_unavailable"
		}
		stamp := now()
		item := CrossGroupRequest{ID: id(), OwnerID: owner, RequesterGroupID: r.GroupID, ProviderGroupID: provider, CapabilityID: args.CapabilityID, Title: strings.TrimSpace(args.Title), RequestText: args.Body, Status: "proposed", Revision: 1, SourceRunID: r.ID, CreatedAt: stamp, UpdatedAt: stamp}
		if _, err := tx.ExecContext(ctx, "INSERT INTO cross_group_requests("+crossRequestColumns+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", item.ID, owner, r.GroupID, provider, args.CapabilityID, item.Title, item.RequestText, item.Status, 1, r.ID, stamp, stamp); err != nil {
			return nil, mapToolError(err)
		}
		return item, ""
	case "offer_result":
		if !p2Text(args.RequestID, 100, true) || !p2Text(args.ArtifactID, 100, true) {
			return nil, "invalid_tool_arguments"
		}
		var request CrossGroupRequest
		request, err := scanCrossRequest(tx.QueryRowContext(ctx, "SELECT "+crossRequestColumns+" FROM cross_group_requests WHERE owner_id=? AND id=?", owner, args.RequestID))
		if err != nil {
			return nil, mapToolError(err)
		}
		if request.Status != "accepted" || request.ProviderGroupID != r.GroupID {
			return nil, "request_unavailable"
		}
		var artifactGroup, artifactStatus string
		if err = tx.QueryRowContext(ctx, "SELECT group_id,status FROM artifacts WHERE id=? AND owner_id=?", args.ArtifactID, owner).Scan(&artifactGroup, &artifactStatus); err != nil {
			return nil, mapToolError(err)
		}
		if artifactGroup != r.GroupID || artifactStatus != "approved" {
			return nil, "artifact_not_approved"
		}
		stamp := now()
		item := CrossGroupExchange{ID: id(), OwnerID: owner, RequestID: request.ID, SourceGroupID: r.GroupID, TargetGroupID: request.RequesterGroupID, ArtifactID: args.ArtifactID, Status: "offered", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
		if _, err = tx.ExecContext(ctx, "INSERT INTO cross_group_exchanges("+exchangeColumns+") VALUES(?,?,?,?,?,?,?,?,?,?)", item.ID, owner, request.ID, item.SourceGroupID, item.TargetGroupID, item.ArtifactID, item.Status, 1, stamp, stamp); err != nil {
			return nil, mapToolError(err)
		}
		return item, ""
	default:
		return nil, "unknown_tool"
	}
}
