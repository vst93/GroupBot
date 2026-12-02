package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"groupbot/internal/storage"
)

func (a *API) humanInbox(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.HumanInbox(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) groupControl(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.GroupControl(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
func (a *API) setGroupControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		State            string `json:"state"`
		Reason           string `json:"reason"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.SetGroupControl(r.Context(), owner, r.PathValue("id"), body.State, body.Reason, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
func (a *API) jobs(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.Jobs(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) createJob(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GoalID   string          `json:"goal_id"`
		TaskID   string          `json:"task_id"`
		AgentID  string          `json:"agent_id"`
		EventKey string          `json:"event_key"`
		Payload  json.RawMessage `json:"payload"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CreateJob(r.Context(), owner, storage.JobSpec{GroupID: r.PathValue("id"), GoalID: body.GoalID, TaskID: body.TaskID, AgentID: body.AgentID, EventKey: body.EventKey, Payload: body.Payload})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}
func (a *API) job(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Job(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
func (a *API) cancelJob(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.CancelJob(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
func (a *API) resolveJob(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action        string `json:"action"`
		ExpectedFence int64  `json:"expected_fence"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Action != "reconcile" {
		failure(w, storage.ErrConflict)
		return
	}
	item, err := a.service.Store.ResolveExpiredJob(r.Context(), owner, r.PathValue("id"), body.ExpectedFence)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) artifacts(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.Artifacts(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) reviewArtifact(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Decision         string `json:"decision"`
		Note             string `json:"note"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.ReviewArtifact(r.Context(), owner, r.PathValue("id"), body.Decision, body.Note, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
func (a *API) approvals(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.Approvals(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) reviewApproval(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Decision         string `json:"decision"`
		Note             string `json:"note"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.ReviewApproval(r.Context(), owner, r.PathValue("id"), body.Decision, body.Note, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) revokeApproval(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Note             string `json:"note"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.RevokeApproval(r.Context(), owner, r.PathValue("id"), body.Note, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) mission(w http.ResponseWriter, r *http.Request) {
	groupID := r.PathValue("id")
	if _, err := a.service.Store.Group(r.Context(), owner, groupID); err != nil {
		failure(w, err)
		return
	}
	item, err := a.service.Store.Mission(r.Context(), owner, groupID)
	if errors.Is(err, storage.ErrNotFound) {
		write(w, http.StatusOK, nil)
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
func (a *API) createMission(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CreateMission(r.Context(), owner, r.PathValue("id"), storage.MissionSpec{Title: body.Title, Description: body.Description})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}
func (a *API) updateMission(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision int64   `json:"expected_revision"`
		Title            *string `json:"title"`
		Description      *string `json:"description"`
		Status           *string `json:"status"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.UpdateMission(r.Context(), owner, r.PathValue("id"), storage.MissionPatch{ExpectedRevision: body.ExpectedRevision, Title: body.Title, Description: body.Description, Status: body.Status})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
func (a *API) goals(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.Goals(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) createGoal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MissionID          string   `json:"mission_id"`
		Title              string   `json:"title"`
		Objective          string   `json:"objective"`
		AcceptanceCriteria []string `json:"acceptance_criteria"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CreateGoal(r.Context(), owner, r.PathValue("id"), storage.GoalSpec{MissionID: body.MissionID, Title: body.Title, Objective: body.Objective, AcceptanceCriteria: body.AcceptanceCriteria})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}
func (a *API) goal(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Goal(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
func (a *API) updateGoal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision   int64     `json:"expected_revision"`
		MissionID          *string   `json:"mission_id"`
		Title              *string   `json:"title"`
		Objective          *string   `json:"objective"`
		AcceptanceCriteria *[]string `json:"acceptance_criteria"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.UpdateGoal(r.Context(), owner, r.PathValue("id"), storage.GoalPatch{ExpectedRevision: body.ExpectedRevision, MissionID: body.MissionID, Title: body.Title, Objective: body.Objective, AcceptanceCriteria: body.AcceptanceCriteria})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
func (a *API) transitionGoal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action           string `json:"action"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.TransitionGoal(r.Context(), owner, r.PathValue("id"), strings.TrimSpace(body.Action), body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
func (a *API) goalBudget(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.GoalBudget(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
func (a *API) setGoalBudget(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision  int64    `json:"expected_revision"`
		DailyRunLimit     *int     `json:"daily_run_limit"`
		DailyCostLimitUSD *float64 `json:"daily_cost_limit_usd"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.SetGoalBudget(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision, body.DailyRunLimit, body.DailyCostLimitUSD)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) goalLoop(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.GoalLoop(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
func (a *API) setGoalLoop(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision   int64 `json:"expected_revision"`
		FailureLimit       int   `json:"failure_limit"`
		BaseBackoffSeconds int   `json:"base_backoff_seconds"`
		MaxBackoffSeconds  int   `json:"max_backoff_seconds"`
		NoProgressSeconds  int   `json:"no_progress_seconds"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.SetGoalLoop(r.Context(), owner, r.PathValue("id"), storage.GoalLoopPatch{ExpectedRevision: body.ExpectedRevision, FailureLimit: body.FailureLimit, BaseBackoffSeconds: body.BaseBackoffSeconds, MaxBackoffSeconds: body.MaxBackoffSeconds, NoProgressSeconds: body.NoProgressSeconds})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) driveCandidate(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	selection, err := a.service.Store.SelectDriveTask(r.Context(), owner, r.PathValue("id"), r.PathValue("agent"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, selection)
}

func (a *API) dispatchDriveCandidate(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	var candidate storage.DriveTaskCandidate
	if !decode(w, r, &candidate) {
		return
	}
	job, created, err := a.service.Store.DispatchDriveTask(r.Context(), owner, r.PathValue("id"), r.PathValue("agent"), candidate)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	if created {
		write(w, http.StatusCreated, job)
		return
	}
	write(w, http.StatusOK, job)
}

func (a *API) drive(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Drive(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
func (a *API) updateDrive(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision int64  `json:"expected_revision"`
		InitiativeLevel  int    `json:"initiative_level"`
		Focus            string `json:"focus"`
		Enabled          bool   `json:"enabled"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.UpdateDrive(r.Context(), owner, r.PathValue("id"), storage.DrivePatch{ExpectedRevision: body.ExpectedRevision, InitiativeLevel: body.InitiativeLevel, Focus: body.Focus, Enabled: body.Enabled})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
