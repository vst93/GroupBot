package api

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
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

func (a *API) feishuWebhook(w http.ResponseWriter, r *http.Request) {
	if !a.options.NativeDevelopment || strings.TrimSpace(a.options.FeishuVerificationToken) == "" {
		problem(w, http.StatusConflict, "feishu_not_configured", "Feishu webhook integration is not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128*1024)
	var body struct {
		Type      string `json:"type"`
		Token     string `json:"token"`
		Challenge string `json:"challenge"`
		Header    struct {
			EventID string `json:"event_id"`
		} `json:"header"`
		Event struct {
			Message struct {
				ChatID  string `json:"chat_id"`
				Content string `json:"content"`
			} `json:"message"`
		} `json:"event"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		problem(w, http.StatusBadRequest, "invalid_json", "Feishu event JSON is invalid")
		return
	}
	token := body.Token
	if token == "" {
		token = r.Header.Get("X-Lark-Request-Token")
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(a.options.FeishuVerificationToken)) != 1 {
		problem(w, http.StatusUnauthorized, "invalid_feishu_token", "Feishu verification token is invalid")
		return
	}
	if body.Type == "url_verification" {
		write(w, http.StatusOK, map[string]string{"challenge": body.Challenge})
		return
	}
	if body.Header.EventID == "" || body.Event.Message.ChatID == "" {
		problem(w, http.StatusBadRequest, "invalid_feishu_event", "Feishu event is missing event_id or chat_id")
		return
	}
	content := body.Event.Message.Content
	var encoded struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(content), &encoded) == nil && encoded.Text != "" {
		content = encoded.Text
	}
	_, runs, replayed, err := a.service.Store.IngestFeishuMessage(r.Context(), owner, body.Header.EventID, body.Event.Message.ChatID, content)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusAccepted, map[string]any{"accepted": true, "replayed": replayed, "runs": len(runs)})
}
