package api

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"groupbot/internal/storage"
)

func (a *API) nativeMode(w http.ResponseWriter) bool {
	if !a.options.NativeDevelopment {
		problem(w, 409, "native_development_required", "Use an explicitly enabled new development data directory; existing data is not converted")
		return false
	}
	return true
}

func (a *API) nativeProfiles(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	items, err := a.service.Store.NativeProfiles(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items, "capability": "references_only", "login_verified": false, "autonomous": false})
}

type nativeProfileBody struct {
	Name               string `json:"name"`
	BinaryPath         string `json:"binary_path"`
	CWD                string `json:"cwd"`
	AgentDir           string `json:"agent_dir"`
	TrustMode          string `json:"trust_mode"`
	MaxRunSeconds      int    `json:"max_run_seconds"`
	InheritExtensions  bool   `json:"inherit_extensions"`
	DenyChildProcesses bool   `json:"deny_child_processes"`
	// SkillsDirs are absolute --skill paths; GroupBot stores references only.
	SkillsDirs         []string `json:"skills_dirs"`
	ExpectedGeneration int      `json:"expected_generation"`
	TrustAcknowledged  bool     `json:"trust_acknowledged"`
}

func (a *API) createNativeProfile(w http.ResponseWriter, r *http.Request) {
	a.saveNativeProfile(w, r, "")
}
func (a *API) reviseNativeProfile(w http.ResponseWriter, r *http.Request) {
	a.saveNativeProfile(w, r, r.PathValue("id"))
}
func (a *API) archiveNativeProfile(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	if err := a.service.ArchiveNativeProfile(r.Context(), owner, r.PathValue("id")); err != nil {
		failure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (a *API) saveNativeProfile(w http.ResponseWriter, r *http.Request, profile string) {
	if !a.nativeMode(w) {
		return
	}
	var body nativeProfileBody
	if !decode(w, r, &body) {
		return
	}
	if !body.TrustAcknowledged || body.TrustMode != "personal_trusted_local" {
		problem(w, 422, "native_trust_required", "Personal Profile inherits local account, environment and extensions; it is not a sandbox or autonomous authorization")
		return
	}
	if (profile == "" && body.ExpectedGeneration != 0) || (profile != "" && body.ExpectedGeneration < 1) {
		problem(w, 400, "invalid_generation", "A Profile revision requires its current generation")
		return
	}
	p := storage.NativeProfile{Name: body.Name, BinaryPath: body.BinaryPath, CWD: body.CWD, AgentDir: body.AgentDir, TrustMode: body.TrustMode, MaxRunSeconds: body.MaxRunSeconds, InheritExtensions: body.InheritExtensions, DenyChildProcesses: body.DenyChildProcesses, SkillsDirs: body.SkillsDirs}
	if !p.ValidReference() {
		failure(w, storage.ErrConflict)
		return
	}
	if a.service.NativeChatEnabled() {
		code, err := a.service.CheckNativeProfile(r.Context(), p)
		if err != nil {
			failure(w, err)
			return
		}
		if code == "native_cli_check_busy" {
			problem(w, 409, code, "Finish or reconcile active Pi execution before checking this CLI.")
			return
		}
		if code != "" {
			message := map[string]string{
				"native_cli_path_unavailable":      "The Pi CLI path is missing or not executable by the service account.",
				"native_cwd_unavailable":           "The Profile working directory is not accessible to the service account.",
				"native_agent_dir_unavailable":     "The Pi configuration directory is not accessible to the service account.",
				"native_cli_check_timeout":         "The Pi CLI did not answer the startup check in time.",
				"native_cli_startup_failed":        "Pi started but exited before answering the RPC handshake. Either the entry point is a launcher shim that must spawn (Volta, nvm, Homebrew, wrapper script) while the strict process policy is on, or an inherited extension, package install or stdio MCP server spawns during load. Relax the process policy or disable extension inheritance.",
				"native_configuration_unavailable": "The product extension or the selected paths are unavailable to the service account.",
			}[code]
			if message == "" {
				message = "Pi CLI failed to start in the Profile working directory under the service's execution restrictions."
			}
			problem(w, 422, code, message)
			return
		}
	}
	p, err := a.service.Store.SaveNativeProfile(r.Context(), owner, profile, body.ExpectedGeneration, p)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 201, p)
}

func (a *API) nativeBinding(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	b, err := a.service.Store.NativeBinding(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, b)
}
func (a *API) rebindNativeAgent(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	var body struct {
		ProfileID              string `json:"profile_id"`
		ProfileGeneration      int    `json:"profile_generation"`
		ExpectedGeneration     int    `json:"expected_generation"`
		NewContextAcknowledged bool   `json:"new_context_acknowledged"`
	}
	if !decode(w, r, &body) {
		return
	}
	if !body.NewContextAcknowledged || body.ProfileID == "" || body.ProfileGeneration < 1 || body.ExpectedGeneration < 1 {
		problem(w, 400, "native_context_confirmation_required", "Explicitly confirm a new native context; old references and chat records are retained, not replayed")
		return
	}
	b, err := a.service.RebindNativeAgent(r.Context(), owner, r.PathValue("id"), body.ProfileID, body.ProfileGeneration, body.ExpectedGeneration)
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, b)
}
func (a *API) nativeSessions(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	items, err := a.service.Store.NativeSessions(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	write(w, 200, map[string]any{"items": items})
}

func (a *API) nativeMessageDeliveries(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	after, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if r.URL.Query().Get("after") == "" {
		after, err = 0, nil
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
	}
	if err != nil || after < 0 || limit < 1 || limit > 199 {
		problem(w, 400, "invalid_delivery_cursor", "after must be a nonnegative sequence and limit must be 1..199")
		return
	}
	items, err := a.service.Store.NativeMessageDeliveries(r.Context(), owner, r.PathValue("id"), after, limit+1)
	if err != nil {
		failure(w, err)
		return
	}
	sequences := []int64{}
	for _, item := range items {
		if len(sequences) == 0 || sequences[len(sequences)-1] != item.Seq {
			sequences = append(sequences, item.Seq)
		}
	}
	hasMore := len(sequences) > limit
	next := after
	if hasMore {
		next = sequences[limit-1]
		end := 0
		for end < len(items) && items[end].Seq <= next {
			end++
		}
		items = items[:end]
	} else if len(sequences) > 0 {
		next = sequences[len(sequences)-1]
	}
	write(w, 200, map[string]any{"items": items, "next_cursor": next, "has_more": hasMore})
}

// Discovery is owner-only and does not execute candidates. When PATH selects a
// Volta shim first, prefer another Pi entry outside Volta's shim directory.
func (a *API) discoverPi(w http.ResponseWriter, r *http.Request) {
	binary, err := exec.LookPath("pi")
	if err != nil || !filepath.IsAbs(binary) {
		binary = ""
	}
	if isVoltaShim(binary) {
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if !filepath.IsAbs(dir) {
				continue
			}
			candidate, err := exec.LookPath(filepath.Join(dir, "pi"))
			if err == nil && !isVoltaShim(candidate) {
				binary = candidate
				break
			}
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		problem(w, 500, "cwd_unavailable", "Cannot determine the server working directory")
		return
	}
	result := map[string]string{"binary_path": binary, "cwd": cwd}
	if isVoltaShim(binary) {
		result["launcher"] = "volta"
	}
	write(w, 200, result)
}

func isVoltaShim(path string) bool {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		// Check the original path too. Volta's shims may be links to volta-shim.
		if voltaBin(filepath.Dir(resolved)) {
			return true
		}
	}
	return voltaBin(filepath.Dir(path))
}

func voltaBin(dir string) bool {
	return (strings.EqualFold(filepath.Base(dir), "bin") && strings.EqualFold(filepath.Base(filepath.Dir(dir)), ".volta")) ||
		(filepath.IsAbs(os.Getenv("VOLTA_HOME")) && dir == filepath.Join(os.Getenv("VOLTA_HOME"), "bin"))
}

func (a *API) discoverPiModels(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	write(w, 200, readPiModelCatalog(""))
}
