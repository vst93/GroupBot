package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

type Mission struct {
	ID          string `json:"id"`
	GroupID     string `json:"group_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Revision    int64  `json:"revision"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}
type MissionSpec struct{ Title, Description string }
type MissionPatch struct {
	ExpectedRevision int64
	Title            *string
	Description      *string
	Status           *string
}
type Goal struct {
	ID                 string   `json:"id"`
	GroupID            string   `json:"group_id"`
	MissionID          string   `json:"mission_id"`
	Title              string   `json:"title"`
	Objective          string   `json:"objective"`
	AcceptanceCriteria []string `json:"acceptance_criteria"`
	Status             string   `json:"status"`
	Revision           int64    `json:"revision"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
}
type GoalSpec struct {
	MissionID          string
	Title              string
	Objective          string
	AcceptanceCriteria []string
}
type GoalPatch struct {
	ExpectedRevision   int64
	MissionID          *string
	Title              *string
	Objective          *string
	AcceptanceCriteria *[]string
}
type Drive struct {
	AgentID         string `json:"agent_id"`
	InitiativeLevel int    `json:"initiative_level"`
	Focus           string `json:"focus"`
	Enabled         bool   `json:"enabled"`
	Revision        int64  `json:"revision"`
	UpdatedAt       string `json:"updated_at"`
}
type DrivePatch struct {
	ExpectedRevision int64
	InitiativeLevel  int
	Focus            string
	Enabled          bool
}

const missionColumns = "id,group_id,title,description,status,revision,created_at,updated_at"
const goalColumns = "id,group_id,COALESCE(mission_id,''),title,objective,acceptance_criteria,status,revision,created_at,updated_at"

func scanMission(row interface{ Scan(...any) error }) (Mission, error) {
	var item Mission
	err := row.Scan(&item.ID, &item.GroupID, &item.Title, &item.Description, &item.Status, &item.Revision, &item.CreatedAt, &item.UpdatedAt)
	return item, mapped(err)
}
func scanGoal(row interface{ Scan(...any) error }) (Goal, error) {
	var item Goal
	var criteria string
	err := row.Scan(&item.ID, &item.GroupID, &item.MissionID, &item.Title, &item.Objective, &criteria, &item.Status, &item.Revision, &item.CreatedAt, &item.UpdatedAt)
	if err == nil {
		err = json.Unmarshal([]byte(criteria), &item.AcceptanceCriteria)
	}
	if err == nil && item.AcceptanceCriteria == nil {
		item.AcceptanceCriteria = []string{}
	}
	return item, mapped(err)
}
func scanDrive(row interface{ Scan(...any) error }) (Drive, error) {
	var item Drive
	var enabled int
	err := row.Scan(&item.AgentID, &item.InitiativeLevel, &item.Focus, &enabled, &item.Revision, &item.UpdatedAt)
	item.Enabled = enabled == 1
	return item, mapped(err)
}
func validGoalText(value string, max int) bool {
	return strings.TrimSpace(value) != "" && utf8.ValidString(value) && len(value) <= max
}
func normalizeCriteria(input []string) ([]string, error) {
	if len(input) == 0 || len(input) > 32 {
		return nil, ErrConflict
	}
	out := make([]string, 0, len(input))
	seen := map[string]bool{}
	for _, item := range input {
		item = strings.TrimSpace(item)
		if !validGoalText(item, 500) || seen[item] {
			return nil, ErrConflict
		}
		seen[item] = true
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) CreateMission(ctx context.Context, owner, group string, spec MissionSpec) (Mission, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Mission{}, err
	}
	spec.Title = strings.TrimSpace(spec.Title)
	if !validGoalText(spec.Title, 160) || !utf8.ValidString(spec.Description) || len(spec.Description) > 4000 {
		return Mission{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Mission{}, err
	}
	defer tx.Rollback()
	g, err := scanGroup(tx.QueryRowContext(ctx, "SELECT "+groupColumns+" FROM groups WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=groups.id)", group, owner))
	if err != nil {
		return Mission{}, err
	}
	stamp := now()
	item := Mission{ID: id(), GroupID: group, Title: spec.Title, Description: spec.Description, Status: "active", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
	_, err = tx.ExecContext(ctx, "INSERT INTO missions(id,owner_id,group_id,title,description,created_at,updated_at) VALUES(?,?,?,?,?,?,?)", item.ID, owner, group, item.Title, item.Description, item.CreatedAt, item.UpdatedAt)
	if err != nil {
		return Mission{}, mappedConstraint(err)
	}
	if err = event(ctx, tx, g.MainConversationID, "mission.created", item); err != nil {
		return Mission{}, err
	}
	return item, tx.Commit()
}
func (s *Store) Mission(ctx context.Context, owner, group string) (Mission, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Mission{}, err
	}
	return scanMission(s.db.QueryRowContext(ctx, "SELECT "+missionColumns+" FROM missions m WHERE m.owner_id=? AND m.group_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=m.group_id)", owner, group))
}
func (s *Store) UpdateMission(ctx context.Context, owner, group string, patch MissionPatch) (Mission, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Mission{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Mission{}, err
	}
	defer tx.Rollback()
	item, err := scanMission(tx.QueryRowContext(ctx, "SELECT "+missionColumns+" FROM missions m WHERE m.owner_id=? AND m.group_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=m.group_id)", owner, group))
	if err != nil {
		return item, err
	}
	if item.Status == "archived" || patch.ExpectedRevision != item.Revision || patch.Title == nil && patch.Description == nil && patch.Status == nil {
		return item, ErrConflict
	}
	if patch.Title != nil {
		item.Title = strings.TrimSpace(*patch.Title)
		if !validGoalText(item.Title, 160) {
			return item, ErrConflict
		}
	}
	if patch.Description != nil {
		item.Description = *patch.Description
		if !utf8.ValidString(item.Description) || len(item.Description) > 4000 {
			return item, ErrConflict
		}
	}
	if patch.Status != nil {
		if (*patch.Status != "active" && *patch.Status != "paused" && *patch.Status != "archived") || *patch.Status == item.Status {
			return item, ErrConflict
		}
		if *patch.Status == "archived" {
			var openGoals int
			if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM goals WHERE mission_id=? AND status NOT IN ('completed','cancelled')", item.ID).Scan(&openGoals); err != nil {
				return item, err
			}
			if openGoals > 0 {
				return item, ErrConflict
			}
		}
		if *patch.Status != "active" {
			var active int
			query := "SELECT (SELECT count(*) FROM scheduler_jobs j JOIN goals g ON g.id=j.goal_id WHERE g.mission_id=? AND j.status='leased') + (SELECT count(*) FROM runs r WHERE r.status IN ('queued','running','interrupted') AND (EXISTS(SELECT 1 FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE g.mission_id=? AND t.claim_run_id=r.id) OR EXISTS(SELECT 1 FROM scheduler_jobs j JOIN goals g ON g.id=j.goal_id WHERE g.mission_id=? AND j.run_id=r.id)))"
			if err = tx.QueryRowContext(ctx, query, item.ID, item.ID, item.ID).Scan(&active); err != nil {
				return item, err
			}
			if active > 0 {
				return item, ErrConflict
			}
		}
		item.Status = *patch.Status
	}
	item.Revision++
	item.UpdatedAt = now()
	_, err = tx.ExecContext(ctx, "UPDATE missions SET title=?,description=?,status=?,revision=?,updated_at=? WHERE owner_id=? AND group_id=? AND revision=?", item.Title, item.Description, item.Status, item.Revision, item.UpdatedAt, owner, group, patch.ExpectedRevision)
	if err != nil {
		return item, err
	}
	conversation, err := mainConversation(ctx, tx, group)
	if err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "mission.updated", item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}
func mainConversation(ctx context.Context, tx *sql.Tx, group string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", group).Scan(&id)
	return id, err
}

func (s *Store) CreateGoal(ctx context.Context, owner, group string, spec GoalSpec) (Goal, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Goal{}, err
	}
	spec.Title = strings.TrimSpace(spec.Title)
	spec.Objective = strings.TrimSpace(spec.Objective)
	if !validGoalText(spec.Title, 200) || !validGoalText(spec.Objective, 4000) {
		return Goal{}, ErrConflict
	}
	criteria, err := normalizeCriteria(spec.AcceptanceCriteria)
	if err != nil {
		return Goal{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Goal{}, err
	}
	defer tx.Rollback()
	g, err := scanGroup(tx.QueryRowContext(ctx, "SELECT "+groupColumns+" FROM groups WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=groups.id)", group, owner))
	if err != nil {
		return Goal{}, err
	}
	if spec.MissionID != "" {
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM missions WHERE id=? AND group_id=? AND owner_id=? AND status!='archived'", spec.MissionID, group, owner).Scan(&count); err != nil {
			return Goal{}, err
		}
		if count != 1 {
			return Goal{}, ErrNotFound
		}
	}
	encoded, _ := json.Marshal(criteria)
	stamp := now()
	item := Goal{ID: id(), GroupID: group, MissionID: spec.MissionID, Title: spec.Title, Objective: spec.Objective, AcceptanceCriteria: criteria, Status: "draft", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
	_, err = tx.ExecContext(ctx, "INSERT INTO goals(id,owner_id,group_id,mission_id,title,objective,acceptance_criteria,created_at,updated_at) VALUES(?,?,?,NULLIF(?,''),?,?,?,?,?)", item.ID, owner, group, item.MissionID, item.Title, item.Objective, string(encoded), stamp, stamp)
	if err != nil {
		return Goal{}, mappedConstraint(err)
	}
	if err = event(ctx, tx, g.MainConversationID, "goal.created", item); err != nil {
		return Goal{}, err
	}
	return item, tx.Commit()
}
func (s *Store) Goals(ctx context.Context, owner, group string) ([]Goal, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE owner_id=? AND group_id=? ORDER BY created_at DESC,id", owner, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Goal{}
	for rows.Next() {
		item, e := scanGoal(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (s *Store) Goal(ctx context.Context, owner, id string) (Goal, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Goal{}, err
	}
	return scanGoal(s.db.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals g WHERE g.id=? AND g.owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=g.group_id)", id, owner))
}
func (s *Store) UpdateGoal(ctx context.Context, owner, id string, patch GoalPatch) (Goal, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Goal{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Goal{}, err
	}
	defer tx.Rollback()
	item, err := scanGoal(tx.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals g WHERE g.id=? AND g.owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=g.group_id)", id, owner))
	if err != nil {
		return item, err
	}
	if patch.ExpectedRevision != item.Revision || patch.Title == nil && patch.Objective == nil && patch.AcceptanceCriteria == nil && patch.MissionID == nil {
		return item, ErrConflict
	}
	if item.Status != "draft" && item.Status != "paused" {
		return item, ErrConflict
	}
	if patch.Title != nil {
		item.Title = strings.TrimSpace(*patch.Title)
		if !validGoalText(item.Title, 200) {
			return item, ErrConflict
		}
	}
	if patch.Objective != nil {
		item.Objective = strings.TrimSpace(*patch.Objective)
		if !validGoalText(item.Objective, 4000) {
			return item, ErrConflict
		}
	}
	if patch.AcceptanceCriteria != nil {
		item.AcceptanceCriteria, err = normalizeCriteria(*patch.AcceptanceCriteria)
		if err != nil {
			return item, err
		}
	}
	if patch.MissionID != nil {
		item.MissionID = strings.TrimSpace(*patch.MissionID)
		if item.MissionID != "" {
			var n int
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM missions WHERE id=? AND group_id=? AND owner_id=? AND status!='archived'", item.MissionID, item.GroupID, owner).Scan(&n)
			if err != nil {
				return item, err
			}
			if n != 1 {
				return item, ErrNotFound
			}
		}
	}
	encoded, _ := json.Marshal(item.AcceptanceCriteria)
	item.Revision++
	item.UpdatedAt = now()
	_, err = tx.ExecContext(ctx, "UPDATE goals SET mission_id=NULLIF(?,''),title=?,objective=?,acceptance_criteria=?,revision=?,updated_at=? WHERE id=? AND owner_id=? AND revision=?", item.MissionID, item.Title, item.Objective, string(encoded), item.Revision, item.UpdatedAt, id, owner, patch.ExpectedRevision)
	if err != nil {
		return item, err
	}
	conversation, err := mainConversation(ctx, tx, item.GroupID)
	if err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "goal.updated", item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}
func (s *Store) TransitionGoal(ctx context.Context, owner, id, action string, expectedRevision int64) (Goal, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Goal{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Goal{}, err
	}
	defer tx.Rollback()
	item, err := scanGoal(tx.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals g WHERE g.id=? AND g.owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=g.group_id)", id, owner))
	if err != nil {
		return item, err
	}
	if expectedRevision != item.Revision {
		return item, ErrConflict
	}
	status := ""
	switch action {
	case "start":
		if item.Status != "draft" {
			return item, ErrConflict
		}
		if item.MissionID != "" {
			var missionStatus string
			if err = tx.QueryRowContext(ctx, "SELECT status FROM missions WHERE id=?", item.MissionID).Scan(&missionStatus); err != nil {
				return item, err
			}
			if missionStatus != "active" {
				return item, ErrConflict
			}
		}
		status = "active"
	case "pause":
		if item.Status != "active" {
			return item, ErrConflict
		}
		var active int
		if err = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM tasks t LEFT JOIN runs r ON r.id=t.claim_run_id WHERE t.goal_id=? AND (t.status IN ('claimed','needs_review') OR r.status IN ('queued','running','interrupted'))) + (SELECT count(*) FROM scheduler_jobs j JOIN runs r ON r.id=j.run_id WHERE j.goal_id=? AND r.status IN ('queued','running','interrupted'))", id, id).Scan(&active); err != nil {
			return item, err
		}
		if active > 0 {
			return item, ErrConflict
		}
		var leasedJobs int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM scheduler_jobs WHERE goal_id=? AND status='leased'", id).Scan(&leasedJobs); err != nil {
			return item, err
		}
		if leasedJobs > 0 {
			return item, ErrConflict
		}
		status = "paused"
	case "resume":
		if item.Status != "paused" {
			return item, ErrConflict
		}
		if item.MissionID != "" {
			var missionStatus string
			if err = tx.QueryRowContext(ctx, "SELECT status FROM missions WHERE id=?", item.MissionID).Scan(&missionStatus); err != nil {
				return item, err
			}
			if missionStatus != "active" {
				return item, ErrConflict
			}
		}
		status = "active"
	case "complete":
		if item.Status != "active" {
			return item, ErrConflict
		}
		var taskCount, incomplete, missingArtifact int
		if err = tx.QueryRowContext(ctx, "SELECT count(*),COALESCE(sum(CASE WHEN t.status!='completed' THEN 1 ELSE 0 END),0),COALESCE(sum(CASE WHEN NOT EXISTS(SELECT 1 FROM artifacts a WHERE a.task_id=t.id AND a.source_run_id=t.completion_run_id AND a.status='approved') THEN 1 ELSE 0 END),0) FROM tasks t WHERE t.goal_id=?", id).Scan(&taskCount, &incomplete, &missingArtifact); err != nil {
			return item, err
		}
		if taskCount == 0 || incomplete != 0 || missingArtifact != 0 {
			return item, ErrConflict
		}
		var activeRuns int
		if err = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM runs r JOIN tasks t ON t.claim_run_id=r.id WHERE t.goal_id=? AND r.status IN ('queued','running','interrupted')) + (SELECT count(*) FROM runs r JOIN scheduler_jobs j ON j.run_id=r.id WHERE j.goal_id=? AND r.status IN ('queued','running','interrupted'))", id, id).Scan(&activeRuns); err != nil {
			return item, err
		}
		if activeRuns != 0 {
			return item, ErrConflict
		}
		var outstandingJobs int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM scheduler_jobs WHERE goal_id=? AND status IN ('queued','leased','waiting')", id).Scan(&outstandingJobs); err != nil {
			return item, err
		}
		if outstandingJobs != 0 {
			return item, ErrConflict
		}
		if item.MissionID != "" {
			var missionStatus string
			if err = tx.QueryRowContext(ctx, "SELECT status FROM missions WHERE id=? AND owner_id=?", item.MissionID, owner).Scan(&missionStatus); err != nil {
				return item, mapped(err)
			}
			if missionStatus != "active" {
				return item, ErrConflict
			}
		}
		status = "completed"
	case "cancel":
		if item.Status == "cancelled" || item.Status == "completed" {
			return item, ErrConflict
		}
		var active int
		if err = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM tasks t LEFT JOIN runs r ON r.id=t.claim_run_id WHERE t.goal_id=? AND (t.status IN ('claimed','needs_review') OR r.status IN ('queued','running','interrupted'))) + (SELECT count(*) FROM scheduler_jobs j JOIN runs r ON r.id=j.run_id WHERE j.goal_id=? AND r.status IN ('queued','running','interrupted'))", id, id).Scan(&active); err != nil {
			return item, err
		}
		if active > 0 {
			return item, ErrConflict
		}
		var leasedJobs int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM scheduler_jobs WHERE goal_id=? AND status='leased'", id).Scan(&leasedJobs); err != nil {
			return item, err
		}
		if leasedJobs > 0 {
			return item, ErrConflict
		}
		status = "cancelled"
	default:
		return item, ErrConflict
	}
	if status == "cancelled" {
		if _, err = tx.ExecContext(ctx, "UPDATE tasks SET status='cancelled',updated_at=? WHERE goal_id=? AND status='pending'", now(), id); err != nil {
			return item, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE scheduler_jobs SET status='cancelled',lease_owner='',lease_until=NULL,updated_at=? WHERE goal_id=? AND status IN ('queued','waiting')", now(), id); err != nil {
			return item, err
		}
	}
	item.Status = status
	item.Revision++
	item.UpdatedAt = now()
	if _, err = tx.ExecContext(ctx, "UPDATE goals SET status=?,revision=?,updated_at=? WHERE id=? AND owner_id=?", status, item.Revision, item.UpdatedAt, id, owner); err != nil {
		return item, err
	}
	if action == "resume" {
		if err = recordGoalProgress(ctx, tx, id); err != nil {
			return item, err
		}
	}
	conversation, err := mainConversation(ctx, tx, item.GroupID)
	if err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "goal."+action, item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}
func (s *Store) Drive(ctx context.Context, owner, agent string) (Drive, error) {
	item, err := scanDrive(s.db.QueryRowContext(ctx, "SELECT d.agent_id,d.initiative_level,d.focus,d.enabled,d.revision,d.updated_at FROM agent_drives d JOIN agents a ON a.id=d.agent_id WHERE d.agent_id=? AND a.owner_id=?", agent, owner))
	if err == nil {
		return item, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return item, err
	}
	if _, e := s.Agent(ctx, owner, agent); e != nil {
		return Drive{}, e
	}
	return Drive{AgentID: agent, InitiativeLevel: 0, Enabled: true}, nil
}
func (s *Store) UpdateDrive(ctx context.Context, owner, agent string, patch DrivePatch) (Drive, error) {
	if patch.InitiativeLevel < 0 || patch.InitiativeLevel > 3 || !utf8.ValidString(patch.Focus) || len(patch.Focus) > 2000 {
		return Drive{}, ErrConflict
	}
	if _, err := s.Agent(ctx, owner, agent); err != nil {
		return Drive{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Drive{}, err
	}
	defer tx.Rollback()
	current, err := scanDrive(tx.QueryRowContext(ctx, "SELECT agent_id,initiative_level,focus,enabled,revision,updated_at FROM agent_drives WHERE agent_id=?", agent))
	if errors.Is(err, ErrNotFound) {
		if patch.ExpectedRevision != 0 {
			return Drive{}, ErrConflict
		}
		stamp := now()
		item := Drive{AgentID: agent, InitiativeLevel: patch.InitiativeLevel, Focus: patch.Focus, Enabled: patch.Enabled, Revision: 1, UpdatedAt: stamp}
		enabled := 0
		if item.Enabled {
			enabled = 1
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO agent_drives(agent_id,initiative_level,focus,enabled,revision,updated_at) VALUES(?,?,?,?,?,?)", agent, item.InitiativeLevel, item.Focus, enabled, item.Revision, stamp)
		if err != nil {
			return Drive{}, mappedConstraint(err)
		}
		return item, tx.Commit()
	}
	if err != nil {
		return Drive{}, err
	}
	if patch.ExpectedRevision != current.Revision {
		return current, ErrConflict
	}
	current.InitiativeLevel = patch.InitiativeLevel
	current.Focus = patch.Focus
	current.Enabled = patch.Enabled
	current.Revision++
	current.UpdatedAt = now()
	enabled := 0
	if current.Enabled {
		enabled = 1
	}
	_, err = tx.ExecContext(ctx, "UPDATE agent_drives SET initiative_level=?,focus=?,enabled=?,revision=?,updated_at=? WHERE agent_id=? AND revision=?", current.InitiativeLevel, current.Focus, enabled, current.Revision, current.UpdatedAt, agent, patch.ExpectedRevision)
	if err != nil {
		return current, err
	}
	return current, tx.Commit()
}
