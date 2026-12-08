package api

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"groupbot/internal/storage"
)

// uploadAttachment accepts one raw body with the filename and type in headers.
// Multipart is deliberately avoided: the only fields are headers, and a raw
// body lets the size limit apply before anything is buffered.
func (a *API) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	filename := r.Header.Get("X-GroupBot-Filename")
	mediaType := r.Header.Get("Content-Type")
	if strings.TrimSpace(filename) == "" {
		problem(w, 400, "filename_required", "X-GroupBot-Filename must name the file")
		return
	}
	// Content-Length is advisory; the reader below enforces the real limit.
	if r.ContentLength > storage.MaxAttachmentBytes {
		problem(w, 413, "attachment_too_large", "Attachments are limited to 8 MiB")
		return
	}
	item, err := a.service.Store.CreateAttachment(r.Context(), owner, r.PathValue("id"), filename, mediaType, io.LimitReader(r.Body, storage.MaxAttachmentBytes+1), r.ContentLength)
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 400, "invalid_attachment", "Provide an allowed media type and a nonempty file up to 8 MiB; a PDF must be unencrypted and parseable")
		return
	}
	if errors.Is(err, storage.ErrNotFound) {
		problem(w, 404, "conversation_not_found", "The conversation does not exist or is archived")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 201, item)
}

func (a *API) messageAttachments(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.MessageAttachments(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	// Every attachment carries its conversation, so the binding can be checked
	// without a second lookup.
	for _, item := range items {
		if !conversationReadable(r, item.ConversationID) {
			problem(w, 403, "conversation_not_allowed", "The token is bound to a different conversation")
			return
		}
	}
	write(w, 200, map[string]any{"items": items})
}

// downloadAttachment streams stored bytes for an Owner-visible attachment. The
// stored filename is never used as a path here; only the server-chosen id is.
func (a *API) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Attachment(r.Context(), owner, r.PathValue("id"))
	if errors.Is(err, storage.ErrNotFound) {
		problem(w, 404, "attachment_not_found", "The attachment does not exist")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	// Without this a conversation-bound token could download the bytes of any
	// attachment in any conversation, which is the whole isolation it promises.
	if !conversationReadable(r, item.ConversationID) {
		problem(w, 403, "conversation_not_allowed", "The token is bound to a different conversation")
		return
	}
	body, err := a.service.Store.AttachmentBody(r.Context(), owner, item.ID)
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", item.MediaType)
	w.Header().Set("Content-Length", strconv.FormatInt(item.SizeBytes, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Attachment bytes are untrusted uploads; force download rather than inline
	// rendering so an HTML upload cannot run in the app's origin.
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(item.Filename))
	w.WriteHeader(200)
	_, _ = w.Write(body)
}
