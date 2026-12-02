package api

import (
	"errors"
	"net/http"
	"strings"

	"groupbot/internal/storage"
)

func (a *API) requireNativeGovernance(w http.ResponseWriter) bool {
	return a.nativeMode(w)
}

func checkpointSpecFromBody(objective string, constraints, artifacts, questions []string) storage.CheckpointSpec {
	return storage.CheckpointSpec{
		Objective:     objective,
		Constraints:   constraints,
		ArtifactRefs:  artifacts,
		OpenQuestions: questions,
	}
}

func (a *API) groupCheckpoint(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	item, err := a.service.Store.GroupCheckpoint(r.Context(), owner, r.PathValue("id"))
	if errors.Is(err, storage.ErrNotFound) {
		write(w, http.StatusOK, map[string]any{"checkpoint": nil})
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}

func (a *API) createGroupCheckpoint(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Objective     string   `json:"objective"`
		Constraints   []string `json:"constraints"`
		ArtifactRefs  []string `json:"artifact_refs"`
		OpenQuestions []string `json:"open_questions"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.CreateCheckpoint(r.Context(), owner, r.PathValue("id"), checkpointSpecFromBody(body.Objective, body.Constraints, body.ArtifactRefs, body.OpenQuestions))
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) checkpointHistory(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	after, limit, ok := page(w, r)
	if !ok {
		return
	}
	items, err := a.service.Store.CheckpointHistory(r.Context(), owner, r.PathValue("id"), after, limit)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) reviewCheckpoint(w http.ResponseWriter, r *http.Request) {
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
	item, err := a.service.Store.ReviewCheckpoint(r.Context(), owner, r.PathValue("id"), body.Decision, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) groupBlackboard(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	items, err := a.service.Store.Blackboard(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) setGroupBlackboard(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Key              string `json:"key"`
		Value            string `json:"value"`
		ExpectedRevision int64  `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.SetBlackboard(r.Context(), owner, r.PathValue("id"), strings.TrimSpace(body.Key), body.Value, "", "", body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) reviewMemoryBatch(w http.ResponseWriter, r *http.Request) {
	if !a.requireNativeGovernance(w) {
		return
	}
	var body struct {
		Items []storage.MemoryBatchDecision `json:"items"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.ReviewMemoryBatch(r.Context(), owner, body.Items)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
