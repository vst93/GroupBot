package api

import (
	"groupbot/internal/storage"
	"net/http"
	"strings"
)

func (a *API) groups(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.Groups(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	for i := range items {
		items[i].Native, err = a.service.Store.NativeGroup(r.Context(), owner, items[i].ID)
		if err != nil {
			failure(w, err)
			return
		}
	}
	write(w, 200, map[string]any{"items": items})
}
func (a *API) group(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Group(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	item.Native, err = a.service.Store.NativeGroup(r.Context(), owner, item.ID)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, item)
}
func (a *API) createGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Native  bool     `json:"native"`
		Name    string   `json:"name"`
		Members []string `json:"member_ids"`
		// Leader is optional at creation; it must be one of member_ids.
		Leader string `json:"leader_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if !validName(body.Name, 120) || len(body.Members) > 32 {
		problem(w, 400, "invalid_group", "Provide a name up to 120 characters and at most 32 members")
		return
	}
	var item storage.Group
	var err error
	if body.Native {
		if !a.nativeMode(w) {
			return
		}
		item, err = a.service.Store.CreateNativeGroupWithLeader(r.Context(), owner, body.Name, body.Members, body.Leader)
	} else {
		item, err = a.service.Store.CreateGroupWithLeader(r.Context(), owner, body.Name, body.Members, body.Leader)
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 201, item)
}
func (a *API) archiveGroup(w http.ResponseWriter, r *http.Request) {
	if err := a.service.ArchiveGroup(r.Context(), owner, r.PathValue("id")); err != nil {
		failure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (a *API) updateGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   *string `json:"name"`
		Leader *string `json:"leader_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Name != nil {
		trimmed := strings.TrimSpace(*body.Name)
		body.Name = &trimmed
	}
	if body.Name == nil && body.Leader == nil || body.Name != nil && !validName(*body.Name, 120) {
		problem(w, 400, "invalid_group", "Provide a valid name or leader_id; empty leader_id clears the leader")
		return
	}
	item, err := a.service.Store.UpdateGroup(r.Context(), owner, r.PathValue("id"), body.Name, body.Leader)
	if err != nil {
		failure(w, err)
		return
	}
	item.Native, err = a.service.Store.NativeGroup(r.Context(), owner, item.ID)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, item)
}
func (a *API) members(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.Members(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}
func (a *API) setMember(w http.ResponseWriter, r *http.Request) {
	if err := a.service.SetMember(r.Context(), owner, r.PathValue("id"), r.PathValue("agent"), r.Method == http.MethodPut); err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	w.WriteHeader(204)
}
func (a *API) createThread(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.Title = strings.TrimSpace(body.Title)
	if !validName(body.Title, 120) {
		problem(w, 400, "invalid_title", "Provide a title up to 120 characters")
		return
	}
	item, err := a.service.Store.CreateThread(r.Context(), owner, r.PathValue("id"), body.Title)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 201, item)
}
func (a *API) inbox(w http.ResponseWriter, r *http.Request) {
	after, limit, ok := page(w, r)
	if !ok {
		return
	}
	items, err := a.service.Store.Inbox(r.Context(), owner, r.PathValue("id"), after, limit)
	if err != nil {
		failure(w, err)
		return
	}
	next := after
	if len(items) > 0 {
		next = items[len(items)-1].ID
	}
	write(w, 200, map[string]any{"items": items, "next_cursor": next})
}
