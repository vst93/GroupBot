package api

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	native "groupbot/internal/execution/pi"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
	"groupbot/internal/webui"
)

const owner = "owner"

type Options struct {
	TestReceiptPublicKey    ed25519.PublicKey
	NativeDevelopment       bool
	Models                  []runtime.ModelView
	ACPEnabled              bool
	FeishuVerificationToken string
	// Per-platform signing secrets. They live in configuration, never in the
	// database, so a backup cannot leak them.
	FeishuEncryptKey      string
	DingTalkSignSecret    string
	TelegramWebhookSecret string
}
type API struct {
	options Options
	service *service.Service
	token   string
}

func New(s *service.Service, token string, options ...Options) http.Handler {
	a := &API{service: s, token: token}
	if len(options) > 0 {
		a.options = options[0]
	}
	if a.options.Models == nil {
		a.options.Models = []runtime.ModelView{}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		blocked, err := a.service.NativeExecutionBlocked(r.Context())
		if err != nil {
			failure(w, err)
			return
		}
		runtimes := []string{"mock"}
		if a.service.NativeChatEnabled() {
			runtimes = append(runtimes, "pi-native")
		}
		if a.options.ACPEnabled {
			runtimes = append(runtimes, "acp")
		}
		write(w, 200, map[string]any{"version": "0.1.0-dev", "runtimes": runtimes, "tools": a.agentTools(), "event_transport": "sse", "usage": "provider observations or unknown; billing cost unknown", "owner_mode": "single", "native_development": a.options.NativeDevelopment, "native_chat_ready": a.service.NativeChatEnabled(), "native_chat_unavailable_reason": a.service.NativeChatUnavailableReason(), "native_execution_blocked": blocked})
	})
	mux.HandleFunc("GET /api/v1/profiles/discover-pi", a.discoverPi)
	mux.HandleFunc("GET /api/v1/profiles/discover-pi/models", a.discoverPiModels)
	mux.HandleFunc("GET /api/v1/profiles", a.nativeProfiles)
	mux.HandleFunc("GET /api/v1/profiles/{id}/models", a.nativeProfileModels)
	mux.HandleFunc("POST /api/v1/profiles", a.createNativeProfile)
	mux.HandleFunc("PUT /api/v1/profiles/{id}", a.reviseNativeProfile)
	mux.HandleFunc("DELETE /api/v1/profiles/{id}", a.archiveNativeProfile)
	mux.HandleFunc("GET /api/v1/agents/{id}/tool-policy", a.agentToolPolicy)
	mux.HandleFunc("PATCH /api/v1/agents/{id}/tool-policy", a.setAgentToolPolicy)
	mux.HandleFunc("GET /api/v1/agents/{id}/native-profile", a.nativeBinding)
	mux.HandleFunc("PUT /api/v1/agents/{id}/native-profile", a.rebindNativeAgent)
	mux.HandleFunc("GET /api/v1/conversations/{id}/native-sessions", a.nativeSessions)
	mux.HandleFunc("GET /api/v1/conversations/{id}/native-history", a.nativeHistory)
	mux.HandleFunc("GET /api/v1/conversations/{id}/native-deliveries", a.nativeMessageDeliveries)
	mux.HandleFunc("POST /api/v1/native/collaboration", a.nativeCollaboration)
	mux.HandleFunc("POST /api/v1/native/memory", a.nativeMemory)
	mux.HandleFunc("POST /api/v1/native/directory", a.nativeDirectory)
	mux.HandleFunc("GET /api/v1/groups/{id}/native-collaboration-audit", a.nativeCollaborationAudit)
	mux.HandleFunc("GET /api/v1/tools", func(w http.ResponseWriter, r *http.Request) { write(w, 200, map[string]any{"items": a.agentTools()}) })
	mux.HandleFunc("GET /api/v1/models", func(w http.ResponseWriter, r *http.Request) { write(w, 200, map[string]any{"items": a.options.Models}) })
	mux.HandleFunc("GET /api/v1/human-inbox", a.humanInbox)
	// Token management is Owner-only; a scoped token cannot mint or revoke.
	mux.HandleFunc("GET /api/v1/api-tokens", a.apiTokens)
	mux.HandleFunc("POST /api/v1/api-tokens", a.createAPIToken)
	mux.HandleFunc("POST /api/v1/api-tokens/{id}/revoke", a.revokeAPIToken)
	mux.HandleFunc("GET /api/v1/mcp-servers", a.mcpServers)
	mux.HandleFunc("POST /api/v1/mcp-servers", a.createMCPServer)
	mux.HandleFunc("PATCH /api/v1/mcp-servers/{id}", a.updateMCPServer)
	mux.HandleFunc("DELETE /api/v1/mcp-servers/{id}", a.deleteMCPServer)
	mux.HandleFunc("GET /api/v1/messages/search", a.searchMessages)
	mux.HandleFunc("POST /api/v1/conversations/{id}/attachments", a.uploadAttachment)
	mux.HandleFunc("GET /api/v1/messages/{id}/attachments", a.messageAttachments)
	mux.HandleFunc("GET /api/v1/attachments/{id}", a.downloadAttachment)
	mux.HandleFunc("GET /api/v1/usage", a.usageReport)
	mux.HandleFunc("GET /api/v1/groups", a.groups)
	mux.HandleFunc("POST /api/v1/groups", a.createGroup)
	mux.HandleFunc("GET /api/v1/groups/{id}", a.group)
	mux.HandleFunc("PATCH /api/v1/groups/{id}", a.updateGroup)
	mux.HandleFunc("DELETE /api/v1/groups/{id}", a.archiveGroup)
	mux.HandleFunc("GET /api/v1/schedules", a.scheduledTasks)
	mux.HandleFunc("POST /api/v1/schedules", a.createScheduledTask)
	mux.HandleFunc("PATCH /api/v1/schedules/{id}", a.updateScheduledTask)
	mux.HandleFunc("DELETE /api/v1/schedules/{id}", a.deleteScheduledTask)
	mux.HandleFunc("GET /api/v1/groups/{id}/tool-policy", a.groupToolPolicy)
	mux.HandleFunc("PATCH /api/v1/groups/{id}/tool-policy", a.setGroupToolPolicy)
	mux.HandleFunc("GET /api/v1/groups/{id}/control", a.groupControl)
	mux.HandleFunc("PATCH /api/v1/groups/{id}/control", a.setGroupControl)
	mux.HandleFunc("GET /api/v1/groups/{id}/native-autonomy", a.nativeAutonomyPolicy)
	mux.HandleFunc("PATCH /api/v1/groups/{id}/native-autonomy", a.setNativeAutonomyPolicy)
	mux.HandleFunc("GET /api/v1/groups/{id}/jobs", a.jobs)
	mux.HandleFunc("POST /api/v1/groups/{id}/jobs", a.createJob)
	mux.HandleFunc("GET /api/v1/jobs/{id}", a.job)
	mux.HandleFunc("POST /api/v1/jobs/{id}/cancel", a.cancelJob)
	mux.HandleFunc("POST /api/v1/jobs/{id}/resolve", a.resolveJob)
	mux.HandleFunc("GET /api/v1/groups/{id}/artifacts", a.artifacts)
	mux.HandleFunc("POST /api/v1/artifacts/{id}/review", a.reviewArtifact)
	mux.HandleFunc("POST /api/v1/artifacts/{id}/test-receipts", a.recordTestReceipt)
	mux.HandleFunc("GET /api/v1/artifacts/{id}/test-receipts/{execution}", a.testReceipt)
	mux.HandleFunc("GET /api/v1/artifacts/{id}/checks/json", a.artifactJSONCheck)
	mux.HandleFunc("PUT /api/v1/artifacts/{id}/checks/json", a.checkArtifactJSON)
	mux.HandleFunc("GET /api/v1/groups/{id}/approvals", a.approvals)
	mux.HandleFunc("POST /api/v1/approvals/{id}/review", a.reviewApproval)
	mux.HandleFunc("POST /api/v1/approvals/{id}/revoke", a.revokeApproval)
	mux.HandleFunc("GET /api/v1/groups/{id}/members", a.members)
	mux.HandleFunc("PUT /api/v1/groups/{id}/members/{agent}", a.setMember)
	mux.HandleFunc("DELETE /api/v1/groups/{id}/members/{agent}", a.setMember)
	mux.HandleFunc("POST /api/v1/groups/{id}/conversations", a.createThread)
	mux.HandleFunc("GET /api/v1/groups/{id}/workspaces", a.workspaces)
	mux.HandleFunc("POST /api/v1/groups/{id}/workspaces", a.createWorkspace)
	mux.HandleFunc("GET /api/v1/groups/{id}/tasks", a.tasks)
	mux.HandleFunc("POST /api/v1/groups/{id}/tasks", a.createTask)
	mux.HandleFunc("GET /api/v1/groups/{id}/mission", a.mission)
	mux.HandleFunc("POST /api/v1/groups/{id}/mission", a.createMission)
	mux.HandleFunc("PATCH /api/v1/groups/{id}/mission", a.updateMission)
	mux.HandleFunc("GET /api/v1/groups/{id}/checkpoint", a.groupCheckpoint)
	mux.HandleFunc("POST /api/v1/groups/{id}/checkpoint", a.createGroupCheckpoint)
	mux.HandleFunc("GET /api/v1/groups/{id}/checkpoint/history", a.checkpointHistory)
	mux.HandleFunc("GET /api/v1/groups/{id}/blackboard", a.groupBlackboard)
	mux.HandleFunc("POST /api/v1/groups/{id}/blackboard", a.setGroupBlackboard)
	mux.HandleFunc("POST /api/v1/checkpoints/{id}/review", a.reviewCheckpoint)
	mux.HandleFunc("POST /api/v1/memories/review-batch", a.reviewMemoryBatch)
	mux.HandleFunc("GET /api/v1/groups/{id}/reflection-control", a.reflectionControl)
	mux.HandleFunc("PATCH /api/v1/groups/{id}/reflection-control", a.setReflectionControl)
	mux.HandleFunc("GET /api/v1/groups/{id}/reflections", a.groupReflections)
	mux.HandleFunc("POST /api/v1/reflections/{id}/complete", a.completeReflection)
	mux.HandleFunc("POST /api/v1/reflections/{id}/memory", a.captureReflectionMemory)
	mux.HandleFunc("POST /api/v1/reflections/{id}/strategy", a.createStrategyProposal)
	mux.HandleFunc("POST /api/v1/strategy-proposals/{id}/review", a.reviewStrategyProposal)
	mux.HandleFunc("GET /api/v1/groups/{id}/charter", a.groupCharter)
	mux.HandleFunc("PATCH /api/v1/groups/{id}/charter", a.setGroupCharter)
	mux.HandleFunc("GET /api/v1/groups/{id}/proposals", a.groupProposals)
	mux.HandleFunc("POST /api/v1/groups/{id}/proposals", a.groupProposals)
	mux.HandleFunc("PATCH /api/v1/proposals/{id}", a.transitionGroupProposal)
	mux.HandleFunc("GET /api/v1/proposals/{id}/opinions", a.proposalOpinions)
	mux.HandleFunc("POST /api/v1/proposals/{id}/opinions", a.proposalOpinions)
	mux.HandleFunc("GET /api/v1/groups/{id}/capabilities", a.groupCapabilities)
	mux.HandleFunc("POST /api/v1/groups/{id}/capabilities", a.groupCapabilities)
	mux.HandleFunc("GET /api/v1/groups/{id}/capabilities/discover", a.discoverGroupCapabilities)
	mux.HandleFunc("POST /api/v1/capabilities/{id}/revoke", a.revokeGroupCapability)
	mux.HandleFunc("GET /api/v1/groups/{id}/cross-group-requests", a.crossGroupRequests)
	mux.HandleFunc("POST /api/v1/groups/{id}/cross-group-requests", a.crossGroupRequests)
	mux.HandleFunc("GET /api/v1/groups/{id}/cross-group-exchanges", a.groupCrossGroupExchanges)
	mux.HandleFunc("POST /api/v1/cross-group-requests/{id}/review", a.reviewCrossGroupRequest)
	mux.HandleFunc("POST /api/v1/cross-group-requests/{id}/exchange", a.offerCrossGroupExchange)
	mux.HandleFunc("POST /api/v1/cross-group-exchanges/{id}/review", a.reviewCrossGroupExchange)
	mux.HandleFunc("GET /api/v1/groups/{id}/strategy", a.groupStrategyPolicy)
	mux.HandleFunc("GET /api/v1/groups/{id}/strategy/history", a.groupStrategyHistory)
	mux.HandleFunc("POST /api/v1/groups/{id}/strategy/apply", a.applyGroupStrategy)
	mux.HandleFunc("POST /api/v1/groups/{id}/strategy/rollback", a.rollbackGroupStrategy)
	mux.HandleFunc("GET /api/v1/groups/{id}/feishu-bindings", a.feishuBindings)
	mux.HandleFunc("POST /api/v1/groups/{id}/feishu-bindings", a.bindFeishuGroup)
	mux.HandleFunc("POST /api/v1/feishu-bindings/{id}/revoke", a.revokeFeishuBinding)
	// The Feishu path is kept as an alias so an existing webhook URL keeps
	// working; both go through the same verifier and router.
	mux.HandleFunc("POST /api/v1/integrations/feishu/webhook", a.feishuWebhook)
	mux.HandleFunc("POST /api/v1/integrations/im/{platform}/webhook", a.imWebhook)
	mux.HandleFunc("GET /api/v1/groups/{id}/im-bindings", a.imBindings)
	mux.HandleFunc("POST /api/v1/groups/{id}/im-bindings", a.bindIMGroup)
	mux.HandleFunc("POST /api/v1/im-bindings/{id}/revoke", a.revokeIMBinding)
	mux.HandleFunc("GET /api/v1/groups/{id}/goals", a.goals)
	mux.HandleFunc("POST /api/v1/groups/{id}/goals", a.createGoal)
	mux.HandleFunc("GET /api/v1/goals/{id}", a.goal)
	mux.HandleFunc("PATCH /api/v1/goals/{id}", a.updateGoal)
	mux.HandleFunc("POST /api/v1/goals/{id}/transition", a.transitionGoal)
	mux.HandleFunc("GET /api/v1/goals/{id}/budget", a.goalBudget)
	mux.HandleFunc("PATCH /api/v1/goals/{id}/budget", a.setGoalBudget)
	mux.HandleFunc("GET /api/v1/goals/{id}/loop", a.goalLoop)
	mux.HandleFunc("PATCH /api/v1/goals/{id}/loop", a.setGoalLoop)
	mux.HandleFunc("GET /api/v1/agents/{id}/drive", a.drive)
	mux.HandleFunc("GET /api/v1/goals/{id}/drive-candidate/{agent}", a.driveCandidate)
	mux.HandleFunc("POST /api/v1/goals/{id}/drive-candidate/{agent}/dispatch", a.dispatchDriveCandidate)
	mux.HandleFunc("PATCH /api/v1/agents/{id}/drive", a.updateDrive)
	mux.HandleFunc("GET /api/v1/tasks/{id}", a.task)
	mux.HandleFunc("POST /api/v1/tasks/{id}/resolve", a.resolveTask)
	mux.HandleFunc("GET /api/v1/agents/{id}/inbox", a.inbox)
	mux.HandleFunc("GET /api/v1/agents", a.agents)
	mux.HandleFunc("POST /api/v1/agents", a.createAgent)
	mux.HandleFunc("GET /api/v1/agents/{id}", a.agent)
	mux.HandleFunc("PATCH /api/v1/agents/{id}", a.updateAgent)
	mux.HandleFunc("DELETE /api/v1/agents/{id}", a.archiveAgent)
	mux.HandleFunc("GET /api/v1/conversations", a.conversations)
	mux.HandleFunc("GET /api/v1/conversations/unread", a.unreadCounts)
	mux.HandleFunc("POST /api/v1/conversations/{id}/read", a.markConversationRead)
	mux.HandleFunc("POST /api/v1/conversations", a.createConversation)
	mux.HandleFunc("GET /api/v1/conversations/{id}", a.conversation)
	mux.HandleFunc("DELETE /api/v1/conversations/{id}", a.archiveConversation)
	mux.HandleFunc("GET /api/v1/conversations/{id}/messages", a.messages)
	mux.HandleFunc("POST /api/v1/conversations/{id}/messages", a.send)
	mux.HandleFunc("GET /api/v1/conversations/{id}/events", a.events)
	mux.HandleFunc("GET /api/v1/conversations/{id}/run-state", func(w http.ResponseWriter, r *http.Request) {
		state, err := a.service.Store.ConversationRunState(r.Context(), owner, r.PathValue("id"))
		if err != nil {
			failure(w, err)
			return
		}
		write(w, 200, state)
	})
	mux.HandleFunc("GET /api/v1/runs/{id}", a.run)
	mux.HandleFunc("POST /api/v1/runs/{id}/cancel", a.cancel)
	mux.HandleFunc("POST /api/v1/runs/{id}/retry", a.retryRun)
	mux.HandleFunc("GET /api/v1/runs/{id}/usage", a.usage)
	mux.HandleFunc("GET /api/v1/runs/{id}/tools", a.toolAudit)
	mux.HandleFunc("GET /api/v1/memories", a.memories)
	mux.HandleFunc("POST /api/v1/memories", a.createMemory)
	mux.HandleFunc("GET /api/v1/memories/export", a.exportMemories)
	mux.HandleFunc("GET /api/v1/memories/{id}", a.memory)
	mux.HandleFunc("PATCH /api/v1/memories/{id}", a.updateMemory)
	mux.HandleFunc("DELETE /api/v1/memories/{id}", a.deleteMemory)
	mux.HandleFunc("GET /api/v1/memories/{id}/audit", a.memoryAudit)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
			write(w, 200, map[string]string{"status": "ok"})
			return
		}
		if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			webui.Handler().ServeHTTP(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, r.Host) || (u.Scheme != "http" && u.Scheme != "https") {
				problem(w, 403, "origin_rejected", "Origin is not allowed")
				return
			}
		}
		if r.URL.Path == "/api/v1/integrations/feishu/webhook" && r.Method == http.MethodPost {
			a.feishuWebhook(w, r)
			return
		}
		if r.URL.Path == "/api/v1/native/collaboration" && r.Method == http.MethodPost {
			a.nativeCollaboration(w, r)
			return
		}
		if r.URL.Path == "/api/v1/native/memory" && r.Method == http.MethodPost {
			a.nativeMemory(w, r)
			return
		}
		if r.URL.Path == "/api/v1/native/directory" && r.Method == http.MethodPost {
			a.nativeDirectory(w, r)
			return
		}
		if r.URL.Path == "/api/v1/native/mcp" && r.Method == http.MethodPost {
			a.nativeMCP(w, r)
			return
		}
		scoped, allowed, status, message := a.authenticate(r)
		if !allowed {
			w.Header().Set("WWW-Authenticate", "Bearer")
			problem(w, status, "unauthorized", message)
			return
		}
		mux.ServeHTTP(w, withTokenContext(r, scoped))
	})
}
func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func problem(w http.ResponseWriter, status int, code, message string) {
	write(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func failure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		problem(w, 404, "not_found", "Resource not found")
	case errors.Is(err, storage.ErrConflict):
		problem(w, 409, "conflict", "Operation conflicts with current state or idempotency key")
	case errors.Is(err, storage.ErrNoResponder):
		problem(w, 409, "group_empty", "Add an active member before sending a group message")
	case errors.Is(err, storage.ErrQueueFull):
		problem(w, 429, "queue_full", "Pending run limit reached")
	default:
		slog.Error("storage request failed", "error", err)
		problem(w, 500, "internal_error", "Request could not be completed")
	}
}
func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		problem(w, 415, "content_type", "Use application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		problem(w, 413, "body_too_large", "Request body exceeds the limit")
		return false
	}
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		problem(w, 400, "invalid_json", "Body must be a JSON object")
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		problem(w, 400, "invalid_json", "Body must be a valid JSON object with supported fields")
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		problem(w, 400, "invalid_json", "Only one JSON object is allowed")
		return false
	}
	return true
}
func validName(value string, max int) bool {
	return strings.TrimSpace(value) != "" && utf8.ValidString(value) && utf8.RuneCountInString(value) <= max
}
func validText(value string, max int) bool { return utf8.ValidString(value) && len(value) <= max }
func page(w http.ResponseWriter, r *http.Request) (int64, int, bool) {
	after := int64(0)
	limit := 100
	var err error
	if value := r.URL.Query().Get("after"); value != "" {
		after, err = strconv.ParseInt(value, 10, 64)
		if err != nil || after < 0 {
			problem(w, 400, "invalid_cursor", "after must be a nonnegative integer")
			return 0, 0, false
		}
	}
	if value := r.URL.Query().Get("limit"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 200 {
			problem(w, 400, "invalid_limit", "limit must be 1..200")
			return 0, 0, false
		}
	}
	return after, limit, true
}
func (a *API) agents(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.Agents(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}
func (a *API) agent(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Agent(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, item)
}
func (a *API) createAgent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name              string `json:"name"`
		Instructions      string `json:"instructions"`
		Personality       string `json:"personality"`
		Runtime           string `json:"runtime"`
		Tool              string `json:"tool"`
		ModelID           string `json:"model_id"`
		ProfileID         string `json:"profile_id"`
		ProfileGeneration int    `json:"profile_generation"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Tool != "" {
		body.Runtime = body.Tool
	}
	if body.Runtime == "" {
		body.Runtime = "mock"
	}
	if !validName(body.Name, 80) || !validText(body.Instructions, 8000) || !validText(body.Personality, 8000) {
		problem(w, 400, "invalid_agent", "name must be 1..80 characters; personality and instructions at most 8000 bytes")
		return
	}
	if body.Runtime == "pi-native" {
		if !a.nativeMode(w) {
			return
		}
		if body.ProfileID == "" || body.ProfileGeneration < 1 {
			problem(w, 400, "invalid_profile", "Select an existing native Pi Profile")
			return
		}
		profile, err := a.service.Store.NativeProfile(r.Context(), owner, body.ProfileID, body.ProfileGeneration)
		if err != nil {
			failure(w, err)
			return
		}
		if err = nativeProfileModel(profile, body.ModelID); err != nil {
			problem(w, 422, "model_unavailable", "Select a model configured in the chosen Pi Profile, or use its default")
			return
		}
		item, err := a.service.Store.CreateNativeAgentWithDetails(r.Context(), owner, body.Name, body.Instructions, body.Personality, body.ModelID, body.ProfileID, body.ProfileGeneration)
		if err != nil {
			failure(w, err)
			return
		}
		write(w, 201, item)
		return
	}
	if body.ProfileID != "" || body.ProfileGeneration != 0 {
		problem(w, 400, "invalid_profile", "Native Profiles can only be attached to the Pi native tool")
		return
	}
	if body.Runtime != "mock" && body.Runtime != "acp" || body.Runtime == "acp" && !a.options.ACPEnabled {
		problem(w, 422, "tool_unavailable", "Requested tool carrier is not available")
		return
	}
	if body.Runtime == "mock" && body.ModelID != "" {
		problem(w, 400, "invalid_model", "The local test tool does not use a model")
		return
	}
	if body.Runtime == "acp" {
		found := false
		for _, m := range a.options.Models {
			if m.ID == body.ModelID && m.Runtime == body.Runtime && m.Configured {
				found = true
				break
			}
		}
		if !found {
			problem(w, 422, "model_unavailable", "Select a configured model id for the selected tool")
			return
		}
	}
	item, err := a.service.Store.CreateAgentWithDetails(r.Context(), owner, body.Name, body.Instructions, body.Personality, body.Runtime, body.ModelID)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 201, item)
}
func (a *API) updateAgent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name         *string `json:"name"`
		Instructions *string `json:"instructions"`
		Personality  *string `json:"personality"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Name != nil {
		trimmed := strings.TrimSpace(*body.Name)
		body.Name = &trimmed
	}
	if (body.Name == nil && body.Instructions == nil && body.Personality == nil) || (body.Name != nil && !validName(*body.Name, 80)) || (body.Instructions != nil && !validText(*body.Instructions, 8000)) || (body.Personality != nil && !validText(*body.Personality, 8000)) {
		problem(w, 400, "invalid_agent", "Provide supported fields within their limits")
		return
	}
	item, err := a.service.Store.UpdateAgentWithDetails(r.Context(), owner, r.PathValue("id"), body.Name, body.Instructions, body.Personality)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, item)
}
func (a *API) archiveAgent(w http.ResponseWriter, r *http.Request) {
	if err := a.service.ArchiveAgent(r.Context(), owner, r.PathValue("id")); err != nil {
		failure(w, err)
		return
	}
	w.WriteHeader(204)
}
func (a *API) conversations(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.Store.Conversations(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	// A conversation-bound token must not enumerate everything, or the binding
	// would only restrict writes while still exposing private chats.
	if token := scopedTokenFrom(r); token != nil && token.ConversationID != "" {
		filtered := make([]storage.Conversation, 0, 1)
		for _, item := range items {
			if item.ID == token.ConversationID {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	write(w, 200, map[string]any{"items": items})
}

// unreadCounts backs the sidebar badges. It is one query for every
// conversation so the rail does not fan out per item.
func (a *API) unreadCounts(w http.ResponseWriter, r *http.Request) {
	counts, err := a.service.Store.UnreadCounts(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	items := make([]storage.ConversationUnread, 0, len(counts))
	for _, item := range counts {
		items = append(items, item)
	}
	write(w, 200, map[string]any{"items": items, "total": storage.UnreadTotal(counts)})
}

// markConversationRead advances the read cursor. through_seq defaults to the
// latest message so "mark all read" needs no client-side bookkeeping.
func (a *API) markConversationRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ThroughSeq *int64 `json:"through_seq"`
	}
	// A body is optional: without one the newest message is the target.
	if r.ContentLength > 0 {
		if !decode(w, r, &body) {
			return
		}
	}
	through := int64(-1)
	if body.ThroughSeq != nil {
		through = *body.ThroughSeq
	}
	item, err := a.service.Store.MarkConversationRead(r.Context(), owner, r.PathValue("id"), through)
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 400, "invalid_seq", "through_seq must be nonnegative")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, item)
}
func (a *API) conversation(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Conversation(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, item)
}
func (a *API) archiveConversation(w http.ResponseWriter, r *http.Request) {
	if err := a.service.ArchiveConversation(r.Context(), owner, r.PathValue("id")); err != nil {
		failure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (a *API) createConversation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AgentID string `json:"agent_id"`
		Title   string `json:"title"`
	}
	if !decode(w, r, &body) {
		return
	}
	// An untitled conversation keeps an empty title: the client names it in the
	// reader's language, so storing English here would surface in a Chinese sidebar.
	if body.Title != "" && !validName(body.Title, 120) {
		problem(w, 400, "invalid_title", "title must be 1..120 characters")
		return
	}
	item, err := a.service.Store.CreateConversation(r.Context(), owner, body.AgentID, body.Title)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 201, item)
}
func (a *API) messages(w http.ResponseWriter, r *http.Request) {
	after, limit, ok := page(w, r)
	if !ok {
		return
	}
	var items []storage.Message
	var err error
	before := r.URL.Query().Get("before")
	if before != "" {
		cursor := int64(math.MaxInt64)
		if before != "latest" {
			cursor, err = strconv.ParseInt(before, 10, 64)
			if err != nil || cursor < 1 {
				problem(w, 400, "invalid_cursor", "before must be latest or a positive message sequence")
				return
			}
		}
		items, err = a.service.Store.MessagesBefore(r.Context(), owner, r.PathValue("id"), cursor, limit)
	} else {
		items, err = a.service.Store.Messages(r.Context(), owner, r.PathValue("id"), after, limit)
	}
	if err != nil {
		failure(w, err)
		return
	}
	next := after
	if len(items) > 0 {
		next = items[len(items)-1].Seq
		if before != "" {
			next = items[0].Seq
		}
	}
	write(w, 200, map[string]any{"items": items, "next_cursor": next})
}

// usageReport backs the Owner usage page. It aggregates only the Owner's own
// Runs and reports unknown usage separately instead of as zero.
func (a *API) usageReport(w http.ResponseWriter, r *http.Request) {
	days := 30
	if value := r.URL.Query().Get("days"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 365 {
			problem(w, 400, "invalid_days", "days must be 1..365")
			return
		}
		days = parsed
	}
	report, err := a.service.Store.UsageReport(r.Context(), owner, days)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, report)
}

// searchMessages backs the chat search box. It is Owner-scoped in SQL, so a
// query cannot reveal a conversation the caller could not already open.
func (a *API) searchMessages(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 50 {
			problem(w, 400, "invalid_limit", "limit must be 1..50")
			return
		}
		limit = parsed
	}
	// A conversation-bound token searches only its own conversation. The
	// restriction is pushed into SQL rather than applied to the results, so the
	// query cannot observe other conversations at all.
	boundTo := ""
	if token := scopedTokenFrom(r); token != nil {
		boundTo = token.ConversationID
	}
	items, err := a.service.Store.SearchMessagesIn(r.Context(), owner, boundTo, r.URL.Query().Get("q"), limit)
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 400, "invalid_query", "q must be 1..200 characters")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}
func (a *API) nativeUnavailable(w http.ResponseWriter) {
	message := "Native chat execution port is not connected"
	if !native.PlatformSupported {
		message = native.UnsupportedPlatformMessage
	}
	problem(w, http.StatusConflict, a.service.NativeChatUnavailableReason(), message)
}

func (a *API) send(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if strings.TrimSpace(key) == "" || len(key) > 128 {
		problem(w, 400, "idempotency_key_required", "Idempotency-Key must be 1..128 bytes")
		return
	}
	var body struct {
		Content  string   `json:"content"`
		Mentions []string `json:"mentions"`
		// Attachment IDs were uploaded first; the bytes never pass through this
		// JSON body.
		Attachments []string `json:"attachments"`
		// ReplyTo quotes an earlier message in the same conversation.
		ReplyTo string `json:"reply_to"`
		// ContextRefs names excerpts from other conversations the Owner chose to
		// bring in. Only ids are accepted; the server reads the text.
		ContextRefs []storage.ContextRef `json:"context_refs"`
	}
	if !decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Content) == "" || !validText(body.Content, 8000) || len(body.Mentions) > 32 {
		problem(w, 400, "invalid_message", "content must be nonempty and at most 8000 bytes")
		return
	}
	if a.options.NativeDevelopment && !a.service.NativeChatEnabled() {
		c, err := a.service.Store.Conversation(r.Context(), owner, r.PathValue("id"))
		if err != nil {
			failure(w, err)
			return
		}
		if c.GroupID != "" {
			nativeGroup, err := a.service.Store.NativeGroup(r.Context(), owner, c.GroupID)
			if err != nil {
				failure(w, err)
				return
			}
			if nativeGroup && !a.service.NativeChatEnabled() {
				a.nativeUnavailable(w)
				return
			}
		}
		if c.AgentID != "" {
			agent, err := a.service.Store.Agent(r.Context(), owner, c.AgentID)
			if err != nil {
				failure(w, err)
				return
			}
			if agent.Runtime == "pi-native" {
				a.nativeUnavailable(w)
				return
			}
		}
	}
	if len(body.Attachments) > storage.MaxAttachmentsPerMessage {
		problem(w, 400, "too_many_attachments", "At most 5 attachments per message")
		return
	}
	m, runs, replayed, err := a.service.Store.SendMessageWithContext(r.Context(), owner, r.PathValue("id"), key, body.Content, body.Mentions, body.ReplyTo, body.ContextRefs, body.Attachments...)
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	status := http.StatusAccepted
	if replayed {
		status = http.StatusOK
	}
	var run *storage.Run
	if len(runs) == 1 {
		run = &runs[0]
	}
	write(w, status, map[string]any{"message": m, "run": run, "runs": runs, "replayed": replayed})
}
func (a *API) run(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Run(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	// The Run is loaded first because only it knows its conversation. A bound
	// token reading another conversation's Run is refused, and the refusal is a
	// 403 rather than a 404 so it reflects the token's scope, not the record.
	if !conversationReadable(r, item.ConversationID) {
		problem(w, 403, "conversation_not_allowed", "The token is bound to a different conversation")
		return
	}
	write(w, 200, item)
}
func (a *API) cancel(w http.ResponseWriter, r *http.Request) {
	// Cancelling is a state change, so a conversation-bound token must be
	// checked here too: stopping another conversation's Run is exactly the
	// control the binding is supposed to prevent.
	if !a.runInBoundConversation(w, r) {
		return
	}
	item, err := a.service.Cancel(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, item)
}

// retryRun re-queues a failed Run whose message is already durable. It refuses
// unknown side effects so a retry cannot duplicate work.
func (a *API) retryRun(w http.ResponseWriter, r *http.Request) {
	// Retrying re-queues work, so it is a write on the same footing as cancel.
	if !a.runInBoundConversation(w, r) {
		return
	}
	item, err := a.service.Store.RetryRun(r.Context(), owner, r.PathValue("id"))
	if errors.Is(err, storage.ErrConflict) {
		problem(w, 409, "retry_refused", "Only failed or cancelled Runs without unknown side effects can be retried")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	a.service.Changed()
	write(w, 200, item)
}
func (a *API) usage(w http.ResponseWriter, r *http.Request) {
	item, err := a.service.Store.Usage(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	// Usage is a per-Run read, so the same conversation binding applies as for
	// the Run itself.
	run, runErr := a.service.Store.Run(r.Context(), owner, r.PathValue("id"))
	if runErr != nil {
		failure(w, runErr)
		return
	}
	if !conversationReadable(r, run.ConversationID) {
		problem(w, 403, "conversation_not_allowed", "The token is bound to a different conversation")
		return
	}
	write(w, 200, item)
}
func (a *API) events(w http.ResponseWriter, r *http.Request) {
	queryAfter := r.URL.Query().Get("after")
	var after int64
	limit := 100
	var ok bool
	if queryAfter == "latest" {
		if value := r.URL.Query().Get("limit"); value != "" {
			limit, _ = strconv.Atoi(value)
			if limit < 1 || limit > 200 {
				problem(w, 400, "invalid_limit", "limit must be 1..200")
				return
			}
		}
	} else {
		after, limit, ok = page(w, r)
		if !ok {
			return
		}
	}
	conversation := r.PathValue("id")
	if _, err := a.service.Store.Conversation(r.Context(), owner, conversation); err != nil {
		failure(w, err)
		return
	}
	if queryAfter == "latest" {
		var err error
		after, err = a.service.Store.EventCursor(r.Context(), owner, conversation)
		if err != nil {
			failure(w, err)
			return
		}
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		items, err := a.service.Store.Events(r.Context(), owner, conversation, after, limit)
		if err != nil {
			failure(w, err)
			return
		}
		next := after
		if len(items) > 0 {
			next = items[len(items)-1].Cursor
		}
		write(w, 200, map[string]any{"items": items, "next_cursor": next})
		return
	}
	if header := r.Header.Get("Last-Event-ID"); header != "" && r.URL.Query().Get("after") == "" {
		value, err := strconv.ParseInt(header, 10, 64)
		if err != nil || value < 0 {
			problem(w, 400, "invalid_cursor", "Last-Event-ID must be a nonnegative integer")
			return
		}
		after = value
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		problem(w, 500, "stream_unavailable", "Streaming is unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	flush := func(text string) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := io.WriteString(w, text); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !flush(": connected\n\n") {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		changed := a.service.EventSignal()
		items, err := a.service.Store.Events(r.Context(), owner, conversation, after, limit)
		if err != nil {
			return
		}
		for _, item := range items {
			body, err := json.Marshal(item)
			if err != nil {
				return
			}
			if !flush(fmt.Sprintf("id: %d\nevent: %s\ndata: %s\n\n", item.Cursor, item.Type, body)) {
				return
			}
			after = item.Cursor
		}
		if len(items) == limit {
			continue
		}
		select {
		case <-r.Context().Done():
			return
		case <-a.service.Done():
			return
		case <-changed:
		case <-ticker.C:
			if !flush(": heartbeat\n\n") {
				return
			}
		}
	}
}

func (a *API) toolAudit(w http.ResponseWriter, r *http.Request) {
	after, limit, ok := page(w, r)
	if !ok {
		return
	}
	run, runErr := a.service.Store.Run(r.Context(), owner, r.PathValue("id"))
	if runErr != nil {
		failure(w, runErr)
		return
	}
	if !conversationReadable(r, run.ConversationID) {
		problem(w, 403, "conversation_not_allowed", "The token is bound to a different conversation")
		return
	}
	items, err := a.service.Store.ToolAudit(r.Context(), owner, r.PathValue("id"), after, limit)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}

// runInBoundConversation loads the Run and refuses a conversation-bound token
// that does not own it. It writes the response and returns false when the caller
// must stop. Loading the Run first is unavoidable because only the record knows
// its conversation, but the check happens before any state change.
func (a *API) runInBoundConversation(w http.ResponseWriter, r *http.Request) bool {
	token := scopedTokenFrom(r)
	if token == nil || token.ConversationID == "" {
		return true
	}
	run, err := a.service.Store.Run(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return false
	}
	if !token.AllowsConversation(run.ConversationID) {
		problem(w, 403, "conversation_not_allowed", "The token is bound to a different conversation")
		return false
	}
	return true
}
