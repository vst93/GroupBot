package api

import (
	"net/http"
)

func (a *API) feishuBindings(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	items, err := a.service.Store.FeishuBindings(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) bindFeishuGroup(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		ChatID string `json:"chat_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.BindFeishuGroup(r.Context(), owner, r.PathValue("id"), body.ChatID)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) revokeFeishuBinding(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.RevokeFeishuBinding(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

// feishuWebhook is a compatibility alias. It delegates to the shared IM path so
// signature checks and routing cannot drift between two implementations; an
// existing Feishu webhook URL keeps working unchanged.
func (a *API) feishuWebhook(w http.ResponseWriter, r *http.Request) {
	r.SetPathValue("platform", "feishu")
	a.imWebhook(w, r)
}
