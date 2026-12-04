package http

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Tokens in links (an old reset link's ?token=) and the provider's ?code= stay out of the request log; the handler
// still gets them.
func TestRequestLogRedactsSecrets(t *testing.T) {
	var logs bytes.Buffer
	var got string
	h := requestLogger(&logs)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.RawQuery }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/reset-password?token=s3cret&code=c0de&next=/x", nil))
	if strings.Contains(logs.String(), "s3cret") || strings.Contains(logs.String(), "c0de") || !strings.Contains(logs.String(), "/reset-password?") {
		t.Errorf("logged %q", logs.String())
	}
	if got != "token=s3cret&code=c0de&next=/x" {
		t.Errorf("the handler got %q", got)
	}
}
