package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"groupbot/internal/storage"
)

// imEvent is the normalized shape every platform is reduced to. Each platform's
// payload is decoded into this, so routing and idempotency live in one place.
type imEvent struct {
	EventID string
	ChatID  string
	Content string
	// Challenge is set for the URL-verification handshake some platforms send
	// when a webhook is first configured.
	Challenge string
}

func (a *API) imBindings(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.IMBindings(r.Context(), owner, r.PathValue("id"), r.URL.Query().Get("platform"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) bindIMGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		ChatID   string `json:"chat_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.BindIMGroup(r.Context(), owner, body.Platform, r.PathValue("id"), body.ChatID)
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 400, "invalid_im_binding", "Provide a supported platform and a chat_id, and bind a chat to only one Group")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusCreated, item)
}

func (a *API) revokeIMBinding(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	item, err := a.service.Store.RevokeIMBinding(r.Context(), owner, r.PathValue("id"), body.ExpectedRevision)
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 409, "im_binding_conflict", "The binding changed since it was read")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusOK, item)
}

// imWebhook is the shared entry point. Platform-specific verification runs
// before anything is decoded into routing state, so an unauthenticated request
// cannot even probe which chats exist.
func (a *API) imWebhook(w http.ResponseWriter, r *http.Request) {
	platform := strings.ToLower(strings.TrimSpace(r.PathValue("platform")))
	verifier, ok := a.imVerifiers()[platform]
	if !ok {
		problem(w, http.StatusConflict, "im_not_configured", "This IM platform is not configured on the server")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128*1024)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		problem(w, http.StatusRequestEntityTooLarge, "im_body_too_large", "IM event exceeds the size limit")
		return
	}
	if err = verifier.Verify(r, body); err != nil {
		if errors.Is(err, errIMUnconfigured) {
			problem(w, http.StatusConflict, "im_not_configured", "This IM platform is not configured on the server")
			return
		}
		problem(w, http.StatusUnauthorized, "invalid_im_signature", "The IM callback signature is invalid")
		return
	}
	event, err := decodeIMEvent(platform, body)
	if err != nil {
		problem(w, http.StatusBadRequest, "invalid_im_event", "The IM event payload is not understood")
		return
	}
	if event.Challenge != "" {
		// Only the handshake is answered without routing; it creates nothing.
		write(w, http.StatusOK, map[string]string{"challenge": event.Challenge})
		return
	}
	if event.EventID == "" || event.ChatID == "" || strings.TrimSpace(event.Content) == "" {
		problem(w, http.StatusBadRequest, "invalid_im_event", "The IM event is missing event_id, chat_id or content")
		return
	}
	_, runs, replayed, err := a.service.Store.IngestIMMessage(r.Context(), owner, platform, event.EventID, event.ChatID, event.Content)
	if errors.Is(err, storage.ErrNotFound) {
		problem(w, http.StatusNotFound, "im_chat_not_bound", "No active binding for this chat")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, http.StatusAccepted, map[string]any{"accepted": true, "replayed": replayed, "runs": len(runs)})
}

// decodeIMEvent normalizes each platform's payload. Unknown shapes are rejected
// rather than guessed, so a malformed event cannot silently route to a Group.
func decodeIMEvent(platform string, body []byte) (imEvent, error) {
	switch platform {
	case "feishu":
		var payload struct {
			Type      string `json:"type"`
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
		if err := json.Unmarshal(body, &payload); err != nil {
			return imEvent{}, err
		}
		content := payload.Event.Message.Content
		// Feishu sends message text as JSON inside a string.
		var encoded struct {
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(content), &encoded) == nil && encoded.Text != "" {
			content = encoded.Text
		}
		return imEvent{EventID: payload.Header.EventID, ChatID: payload.Event.Message.ChatID, Content: content, Challenge: payload.Challenge}, nil
	case "dingtalk":
		var payload struct {
			MsgID          string `json:"msgId"`
			ConversationID string `json:"conversationId"`
			Text           struct {
				Content string `json:"content"`
			} `json:"text"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return imEvent{}, err
		}
		return imEvent{EventID: payload.MsgID, ChatID: payload.ConversationID, Content: strings.TrimSpace(payload.Text.Content)}, nil
	case "telegram":
		var payload struct {
			UpdateID int64 `json:"update_id"`
			Message  struct {
				Chat struct {
					ID int64 `json:"id"`
				} `json:"chat"`
				Text string `json:"text"`
			} `json:"message"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return imEvent{}, err
		}
		if payload.UpdateID == 0 || payload.Message.Chat.ID == 0 {
			return imEvent{}, errors.New("missing update_id or chat id")
		}
		return imEvent{EventID: strconv.FormatInt(payload.UpdateID, 10), ChatID: strconv.FormatInt(payload.Message.Chat.ID, 10), Content: strings.TrimSpace(payload.Message.Text)}, nil
	}
	return imEvent{}, errors.New("unsupported platform")
}
