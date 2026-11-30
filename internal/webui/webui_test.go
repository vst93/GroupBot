package webui

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesAppAssetsAndDoesNotSPARewriteUnknownFiles(t *testing.T) {
	handler := Handler()
	for _, test := range []struct {
		path       string
		status     int
		content    string
		cache      string
		workerPath string
	}{
		{path: "/", status: 200, content: "GroupBot", cache: "no-cache"},
		{path: "/manifest.webmanifest", status: 200, content: "standalone", cache: "no-cache"},
		{path: "/sw.js", status: 200, content: "groupbot-web-v1", cache: "no-cache", workerPath: "/"},
		{path: "/chat/c-123", status: 200, content: "GroupBot", cache: "no-cache"},
		{path: "/missing.js", status: 404},
	} {
		t.Run(test.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest("GET", test.path, nil)
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status %d, want %d (location %q)", response.Code, test.status, response.Header().Get("Location"))
			}
			if test.content != "" && !contains(response.Body.String(), test.content) {
				t.Fatalf("body does not contain %q", test.content)
			}
			if test.cache != "" && response.Header().Get("Cache-Control") != test.cache {
				t.Fatalf("cache-control %q", response.Header().Get("Cache-Control"))
			}
			if test.workerPath != "" && response.Header().Get("Service-Worker-Allowed") != test.workerPath {
				t.Fatalf("service worker scope %q", response.Header().Get("Service-Worker-Allowed"))
			}
		})
	}
}

func TestHandlerRejectsTraversal(t *testing.T) {
	handler := Handler()
	for _, path := range []string{"/../go.mod", "/%2e%2e/go.mod", "/missing.css"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 404 {
			t.Fatalf("%s returned %d", path, response.Code)
		}
	}
}

func contains(value, fragment string) bool { return strings.Contains(value, fragment) }
