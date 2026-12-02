package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"

	"groupbot/internal/storage"
)

type nativeModel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

type nativeModelCatalog struct {
	Items        []nativeModel `json:"items"`
	DefaultModel string        `json:"default_model,omitempty"`
	Source       string        `json:"source"`
}

// readPiModelCatalog reads only public model metadata from the selected Pi
// configuration. It never reads auth.json, resolves credentials, or starts Pi.
func readPiModelCatalog(agentDir string) nativeModelCatalog {
	dir := agentDir
	if dir == "" {
		dir = os.Getenv("PI_CODING_AGENT_DIR")
	}
	if dir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, ".pi", "agent")
		} else if current, err := user.Current(); err == nil {
			dir = filepath.Join(current.HomeDir, ".pi", "agent")
		}
	}
	catalog := nativeModelCatalog{Items: []nativeModel{}, Source: "pi-profile"}
	if dir == "" {
		return catalog
	}
	var loadProviders func([]byte)
	loadProviders = func(raw []byte) {
		type providerConfig struct {
			Name   string `json:"name"`
			Models []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"models"`
		}
		var envelope struct {
			Providers map[string]providerConfig `json:"providers"`
		}
		_ = json.Unmarshal(raw, &envelope)
		providers := envelope.Providers
		if len(providers) == 0 {
			providers = map[string]providerConfig{}
			_ = json.Unmarshal(raw, &providers)
		}
		seen := map[string]bool{}
		for _, existing := range catalog.Items {
			seen[existing.ID] = true
		}
		for provider, definition := range providers {
			for _, model := range definition.Models {
				if model.ID == "" {
					continue
				}
				id := provider + "/" + model.ID
				if !seen[id] {
					name := model.Name
					if name == "" {
						name = model.ID
					}
					catalog.Items = append(catalog.Items, nativeModel{ID: id, Name: name, Provider: provider})
					seen[id] = true
				}
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "models.json")); err == nil {
		loadProviders(raw)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "models-store.json")); err == nil {
		loadProviders(raw)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
		var settings struct {
			DefaultProvider string `json:"defaultProvider"`
			DefaultModel    string `json:"defaultModel"`
		}
		if json.Unmarshal(raw, &settings) == nil && settings.DefaultModel != "" {
			catalog.DefaultModel = settings.DefaultModel
			if settings.DefaultProvider != "" && !strings.Contains(catalog.DefaultModel, "/") {
				catalog.DefaultModel = settings.DefaultProvider + "/" + settings.DefaultModel
			}
		}
	}
	sort.Slice(catalog.Items, func(i, j int) bool { return catalog.Items[i].ID < catalog.Items[j].ID })
	return catalog
}

func (a *API) nativeProfileModels(w http.ResponseWriter, r *http.Request) {
	if !a.nativeMode(w) {
		return
	}
	profiles, err := a.service.Store.NativeProfiles(r.Context(), owner)
	if err != nil {
		failure(w, err)
		return
	}
	id := r.PathValue("id")
	generation := 0
	if raw := r.URL.Query().Get("generation"); raw != "" {
		if _, scanErr := fmt.Sscanf(raw, "%d", &generation); scanErr != nil {
			problem(w, 400, "invalid_generation", "generation must be a positive integer")
			return
		}
	}
	for _, profile := range profiles {
		if profile.ID == id {
			if generation != 0 {
				profile, err = a.service.Store.NativeProfile(r.Context(), owner, id, generation)
				if err != nil {
					failure(w, err)
					return
				}
			}
			write(w, 200, readPiModelCatalog(profile.AgentDir))
			return
		}
	}
	problem(w, 404, "profile_not_found", "Native Profile was not found")
}

func validateNativeModelID(id string, catalog nativeModelCatalog) bool {
	if id == "" {
		return true
	}
	for _, model := range catalog.Items {
		if model.ID == id {
			return true
		}
	}
	return catalog.DefaultModel == id
}

var errNativeModelUnavailable = errors.New("native model is not available in the selected Pi Profile")

func nativeProfileModel(profile storage.NativeProfile, modelID string) error {
	if !validateNativeModelID(modelID, readPiModelCatalog(profile.AgentDir)) {
		return errNativeModelUnavailable
	}
	if strings.ContainsAny(modelID, "\r\n") || len(modelID) > 300 {
		return errNativeModelUnavailable
	}
	return nil
}
