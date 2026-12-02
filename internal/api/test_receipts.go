package api

import (
	"crypto/ed25519"
	"net/http"

	"groupbot/internal/storage"
)

func (a *API) recordTestReceipt(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	if len(a.options.TestReceiptPublicKey) != ed25519.PublicKeySize {
		problem(w, 409, "test_signer_unconfigured", "Configure the trusted test runner public key")
		return
	}
	var body storage.TestReceipt
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.RecordTestReceipt(r.Context(), owner, r.PathValue("id"), a.options.TestReceiptPublicKey, body)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

func (a *API) testReceipt(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	item, err := a.service.Store.TestReceipt(r.Context(), owner, r.PathValue("id"), r.PathValue("execution"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, item)
}
