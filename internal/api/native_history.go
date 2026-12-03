package api

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// nativeHistory exposes only the GroupBot-owned run/event projection. It never
// reads an ACP/Pi transcript and therefore cannot replay native model history.
func (a *API) nativeHistory(w http.ResponseWriter, r *http.Request) {
	after := int64(0)
	limit := 100
	var err error
	if raw := r.URL.Query().Get("after"); raw != "" {
		after, err = strconv.ParseInt(raw, 10, 64)
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
	}
	if err != nil || after < 0 || limit < 1 || limit > 200 {
		problem(w, http.StatusBadRequest, "invalid_native_history_cursor", "after must be nonnegative and limit must be 1..200")
		return
	}
	conversation := r.PathValue("id")
	if _, err = a.service.Store.Conversation(r.Context(), owner, conversation); err != nil {
		failure(w, err)
		return
	}
	events, err := a.service.Store.Events(r.Context(), owner, conversation, after, limit+1)
	if err != nil {
		failure(w, err)
		return
	}
	items := make([]map[string]any, 0, len(events))
	hasMore := len(events) > limit
	if hasMore {
		events = events[:limit]
	}
	next := after
	for _, event := range events {
		item := map[string]any{
			"cursor":      event.Cursor,
			"type":        event.Type,
			"occurred_at": event.OccurredAt,
		}
		var data struct {
			ID        string `json:"id"`
			RunID     string `json:"run_id"`
			Status    string `json:"status"`
			ErrorCode string `json:"error_code"`
		}
		if json.Unmarshal(event.Data, &data) == nil {
			runID := data.RunID
			if runID == "" {
				runID = data.ID
			}
			if runID != "" {
				item["run_id"] = runID
			}
			if data.Status != "" {
				item["status"] = data.Status
			}
			if data.ErrorCode != "" {
				item["error_code"] = data.ErrorCode
			}
		}
		items = append(items, item)
		next = event.Cursor
	}
	if !hasMore && len(events) == 0 {
		next = after
	}
	write(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next, "has_more": hasMore, "source": "groupbot_run_projection", "native_transcript": "not_available"})
}
