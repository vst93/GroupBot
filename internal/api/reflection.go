package api

import (
	"net/http"
)

func (a *API) reflectionControl(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	item, err := a.service.Store.ReflectionControl(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}

func (a *API) setReflectionControl(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
		Enabled          bool  `json:"enabled"`
		DailyRunLimit    int   `json:"daily_run_limit"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.SetReflectionControl(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision, body.Enabled, body.DailyRunLimit)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) groupReflections(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	_, limit, ok := page(w, r)
	if !ok {
		return
	}
	items, err := a.service.Store.ReflectionRequests(r.Context(), owner, r.PathValue("id"), limit)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) completeReflection(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Worker    string `json:"worker"`
		Status    string `json:"status"`
		Result    string `json:"result"`
		ErrorCode string `json:"error_code"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CompleteReflection(r.Context(), owner, r.PathValue("id"), body.Worker, body.Status, body.Result, body.ErrorCode)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) captureReflectionMemory(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Content     string `json:"content"`
		Sensitivity string `json:"sensitivity"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CaptureReflectionMemory(r.Context(), owner, r.PathValue("id"), body.Content, body.Sensitivity)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) createStrategyProposal(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		ReflectionID string `json:"reflection_id"`
		Title        string `json:"title"`
		Proposal     string `json:"proposal"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CreateStrategyProposal(r.Context(), owner, body.ReflectionID, body.Title, body.Proposal)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) reviewStrategyProposal(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Decision         string `json:"decision"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.ReviewStrategyProposal(r.Context(), owner, r.PathValue("id"), body.Decision, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
