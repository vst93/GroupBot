package api

import (
	"errors"
	"io"
	"mime"
	"net/http"

	"groupbot/internal/storage"
)

func (a *API) artifactJSONCheck(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	c, err := a.service.Store.ArtifactJSONCheck(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, c)
}

func (a *API) checkArtifactJSON(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/octet-stream" {
		problem(w, 415, "content_type", "Use application/octet-stream with the exact artifact bytes")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, storage.MaxArtifactCheckBytes))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			problem(w, 413, "body_too_large", "Artifact exceeds the check limit")
		} else {
			problem(w, 400, "invalid_body", "Could not read artifact bytes")
		}
		return
	}
	c, err := a.service.Store.CheckArtifactJSON(r.Context(), owner, r.PathValue("id"), data)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, c)
}
