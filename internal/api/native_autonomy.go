package api

import "net/http"

func (a *API) nativeAutonomyPolicy(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	item, err := a.service.Store.NativeAutonomyPolicy(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}

func (a *API) setNativeAutonomyPolicy(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	var body struct {
		Enabled          bool  `json:"enabled"`
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.SetNativeAutonomyPolicy(r.Context(), owner, r.PathValue("id"), body.Enabled, body.ExpectedRevision)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}
