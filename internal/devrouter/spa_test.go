package devrouter

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The UI must either serve the built frontend or say it is missing; it must
// never fall back to listing the embedded directory.
func TestSPAHandlerServesBuiltUIOrExplainsMissingAssets(t *testing.T) {
	_, err := fs.Stat(webAssets, "web/dist/index.html")
	built := err == nil

	rr := httptest.NewRecorder()
	NewServer(ServerConfig{}).spaHandler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/stacks/example", nil))

	if built {
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d with built assets", rr.Code)
		}
		return
	}
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d without built assets, want 503; body: %s", rr.Code, rr.Body.String())
	}
}
