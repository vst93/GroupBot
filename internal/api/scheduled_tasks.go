package api

import (
	"net/http"

	"groupbot/internal/storage"
)

type scheduledTaskBody struct {
	Name             string `json:"name"`
	Scope            string `json:"scope"`
	GroupID          string `json:"group_id"`
	AgentID          string `json:"agent_id"`
	GoalID           string `json:"goal_id"`
	TaskID           string `json:"task_id"`
	Prompt           string `json:"prompt"`
	IntervalMinutes  int    `json:"interval_minutes"`
	Enabled          *bool  `json:"enabled"`
	ExpectedRevision int    `json:"expected_revision"`
	Revision         *int   `json:"revision"`
}

func (a *API) scheduledTasks(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	// One list endpoint serves the overview page and per-target views: an Agent
	// filter narrows to that Agent's private schedules.
	group := r.URL.Query().Get("group")
	items, err := a.service.Store.ScheduledTasksFiltered(r.Context(), owner, group, r.URL.Query().Get("agent"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}

func (a *API) createScheduledTask(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	var body scheduledTaskBody
	if !decode(w, r, &body) {
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	item, err := a.service.Store.CreateScheduledTask(r.Context(), owner, storage.ScheduledTaskSpec{
		Name:            body.Name,
		Scope:           body.Scope,
		GroupID:         body.GroupID,
		AgentID:         body.AgentID,
		GoalID:          body.GoalID,
		TaskID:          body.TaskID,
		Prompt:          body.Prompt,
		IntervalMinutes: body.IntervalMinutes,
		Enabled:         enabled,
		CreatedBy:       "owner",
	})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 201, item)
}

func (a *API) updateScheduledTask(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	var body struct {
		Name             *string `json:"name"`
		Prompt           *string `json:"prompt"`
		IntervalMinutes  *int    `json:"interval_minutes"`
		Enabled          *bool   `json:"enabled"`
		AgentID          *string `json:"agent_id"`
		ExpectedRevision int     `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.ExpectedRevision < 1 {
		problem(w, 400, "invalid_revision", "A schedule change requires its current revision")
		return
	}
	item, err := a.service.Store.UpdateScheduledTask(r.Context(), owner, r.PathValue("id"), body.Name, body.Prompt, body.IntervalMinutes, body.Enabled, body.AgentID, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, item)
}

func (a *API) deleteScheduledTask(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	if err := a.service.Store.DeleteScheduledTask(r.Context(), owner, r.PathValue("id")); err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	w.WriteHeader(http.StatusNoContent)
}
