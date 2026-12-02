package runtime

import (
	"errors"
	"net/url"
	"os"
	"regexp"
)

// Model is operator configuration. Only a dedicated environment variable names a credential.
type Model struct {
	Runtime           string `json:"runtime,omitempty"`
	MaxRequestsPerRun int    `json:"max_requests_per_run"`
	ID                string `json:"id"`
	Name              string `json:"name"`
	Provider          string `json:"provider"`
	Model             string `json:"model"`
	API               string `json:"api"`
	BaseURL           string `json:"base_url"`
	APIKeyEnv         string `json:"api_key_env"`
	ContextWindow     int    `json:"context_window"`
	MaxOutputTokens   int    `json:"max_output_tokens"`
	TimeoutMS         int    `json:"timeout_ms"`
}

func (m *Model) Validate() error {
	if m.Runtime == "" {
		m.Runtime = "pi"
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`).MatchString(m.ID) || m.Name == "" || len(m.Name) > 200 || m.Provider == "" || len(m.Provider) > 200 || m.Model == "" || len(m.Model) > 200 {
		return errors.New("model requires valid id, name, provider and model")
	}
	switch m.Runtime {
	case "pi":
		if m.API != "openai-completions" && m.API != "openai-responses" && m.API != "anthropic-messages" {
			return errors.New("unsupported model api")
		}
		u, err := url.Parse(m.BaseURL)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return errors.New("model endpoint must not contain credentials, query or fragment")
		}
		local := u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Hostname() == "localhost"
		if u.Scheme != "https" && !(u.Scheme == "http" && local) {
			return errors.New("model endpoint requires HTTPS or loopback HTTP")
		}
		if !regexp.MustCompile(`^GROUPBOT_MODEL_[A-Z0-9_]{1,100}$`).MatchString(m.APIKeyEnv) {
			return errors.New("model credential reference must use GROUPBOT_MODEL_* environment variables")
		}
	case "codex", "acp":
		if m.API != "" || m.BaseURL != "" || m.APIKeyEnv != "" {
			return errors.New("native protocol models use agent authentication, not provider endpoint credentials")
		}
	default:
		return errors.New("unsupported model runtime")
	}
	if m.MaxRequestsPerRun == 0 {
		m.MaxRequestsPerRun = 1
	}
	if m.MaxRequestsPerRun < 1 || m.MaxRequestsPerRun > 8 {
		return errors.New("invalid model request limit")
	}
	if m.ContextWindow == 0 {
		m.ContextWindow = 16384
	}
	if m.MaxOutputTokens == 0 {
		m.MaxOutputTokens = 512
	}
	if m.TimeoutMS == 0 {
		m.TimeoutMS = 30000
	}
	if m.ContextWindow < 1024 || m.ContextWindow > 2000000 || m.MaxOutputTokens < 1 || m.MaxOutputTokens > 4096 || m.MaxOutputTokens >= m.ContextWindow || m.TimeoutMS < 100 || m.TimeoutMS > 120000 {
		return errors.New("invalid model limits")
	}
	return nil
}

type ModelView struct {
	Runtime           string `json:"runtime"`
	MaxRequestsPerRun int    `json:"max_requests_per_run"`
	ID                string `json:"id"`
	Name              string `json:"name"`
	Provider          string `json:"provider"`
	Model             string `json:"model"`
	API               string `json:"api"`
	Configured        bool   `json:"configured"`
}

func ModelViews(models []Model) []ModelView {
	views := make([]ModelView, 0, len(models))
	for _, m := range models {
		runtimeName := m.Runtime
		if runtimeName == "" {
			runtimeName = "pi"
		}
		configured := runtimeName == "codex" || runtimeName == "acp" || os.Getenv(m.APIKeyEnv) != ""
		views = append(views, ModelView{runtimeName, max(m.MaxRequestsPerRun, 1), m.ID, m.Name, m.Provider, m.Model, m.API, configured})
	}
	return views
}

type Usage struct {
	Source            string   `json:"source"`
	Provider          string   `json:"provider,omitempty"`
	Model             string   `json:"model,omitempty"`
	API               string   `json:"api,omitempty"`
	NetworkAttempts   *int64   `json:"network_attempts"`
	InputTokens       *int64   `json:"input_tokens"`
	OutputTokens      *int64   `json:"output_tokens"`
	CachedInputTokens *int64   `json:"cached_input_tokens"`
	CacheWriteTokens  *int64   `json:"cache_write_tokens"`
	CostUSD           *float64 `json:"cost_usd"`
}
type Receipt struct {
	RunID       string `json:"run_id"`
	SessionID   string `json:"session_id"`
	ContextHash string `json:"context_hash"`
	NativeFile  string `json:"native_file"`
	Restored    bool   `json:"restored"`
	Replayed    bool   `json:"replayed"`
}
type Result struct {
	Text    string   `json:"text"`
	Usage   Usage    `json:"usage"`
	Receipt *Receipt `json:"receipt,omitempty"`
}
type Failure struct {
	Code      string
	Uncertain bool
}

func (e *Failure) Error() string { return e.Code }
