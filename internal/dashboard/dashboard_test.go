package dashboard

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedDashboardAndAssets(t *testing.T) {
	for _, path := range []string{"/", "/assets/app.js", "/assets/preferences.js", "/assets/app.css", "/assets/hls.light.min.js"} {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatalf("asset %s unavailable", path)
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Fatal("missing CSP")
		}
	}
	for _, path := range []string{"/unknown", "/assets/../HLS-LICENSE.txt", "/assets/nonexistent.js"} {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatalf("unexpected asset %s", path)
		}
	}
}
