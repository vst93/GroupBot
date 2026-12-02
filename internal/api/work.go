package api

import (
	"net/http"
	"strings"

	"groupbot/internal/storage"
)

func (a *API) workspaces(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.WorkspaceRoots(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}
func (a *API) createWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if !validName(body.Name, 120) || body.Path == "" {
		problem(w, 400, "invalid_workspace", "Provide a name and an existing absolute directory path")
		return
	}
	item, err := a.service.Store.CreateWorkspaceRoot(r.Context(), owner, r.PathValue("id"), body.Name, body.Path)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 201, item)
}
func (a *API) tasks(w http.ResponseWriter, r *http.Request) {
	after, limit, ok := page(w, r)
	if !ok {
		return
	}
	items, err := a.service.Store.Tasks(r.Context(), owner, r.PathValue("id"), after, limit)
	if err != nil {
		failure(w, err)
		return
	}
	next := after
	if len(items) > 0 {
		next = items[len(items)-1].Cursor
	}
	write(w, 200, map[string]any{"items": items, "next_cursor": next})
}
func (a *API) createTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConversationID  string   `json:"conversation_id"`
		Title           string   `json:"title"`
		WorkType        string   `json:"work_type"`
		Target          string   `json:"target"`
		TargetVersion   string   `json:"target_version"`
		Lane            string   `json:"lane"`
		Variant         string   `json:"variant"`
		WorkspaceRootID string   `json:"workspace_root_id"`
		ResourcePath    string   `json:"resource_path"`
		GoalID          string   `json:"goal_id"`
		DependsOn       []string `json:"depends_on"`
		RequiredCheck   string   `json:"required_check"`
		RequiredTest    string   `json:"required_test"`
		NativeAgentID   string   `json:"native_agent_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.Title = strings.TrimSpace(body.Title)
	body.WorkType = strings.TrimSpace(body.WorkType)
	body.Target = strings.TrimSpace(body.Target)
	body.TargetVersion = strings.TrimSpace(body.TargetVersion)
	if !validName(body.Title, 300) || !validText(body.Title, 300) || !validName(body.WorkType, 100) || !validText(body.WorkType, 100) || !validName(body.Target, 500) || !validText(body.Target, 500) || !validName(body.TargetVersion, 200) || !validText(body.TargetVersion, 200) {
		problem(w, 400, "invalid_task", "Provide bounded task identity, target and version fields")
		return
	}
	item, err := a.service.Store.CreateTask(r.Context(), owner, r.PathValue("id"), body.ConversationID, storage.TaskSpec{Title: body.Title, WorkType: body.WorkType, Target: body.Target, TargetVersion: body.TargetVersion, Lane: body.Lane, Variant: body.Variant, WorkspaceRootID: body.WorkspaceRootID, ResourcePath: body.ResourcePath, GoalID: body.GoalID, DependsOn: body.DependsOn, RequiredCheck: body.RequiredCheck, RequiredTest: body.RequiredTest, NativeAgentID: body.NativeAgentID})
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 201, item)
}
func (a *API) task(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Task(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, item)
}
func (a *API) resolveTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.ResolveTask(r.Context(), owner, r.PathValue("id"), body.Action)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, item)
}
