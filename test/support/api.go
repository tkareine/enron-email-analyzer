package support

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"testing"
	"uuid"
)

func RequestGet(t *testing.T, env *TestEnv, pathAndQuery string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, env.Server.URL+pathAndQuery, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := env.Server.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", pathAndQuery, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// StartResponse is the body of an accepted POST /start response.
type StartResponse struct {
	ID            string `json:"id"`
	Filename      string `json:"filename"`
	AnalysisState string `json:"analysis_state"`
}

type errorResponse struct {
	Error *string `json:"error"`
}

// RequirePostStartResponseAccepted asserts a 202 response for an analysis of filename, and
// returns its body.
func RequirePostStartResponseAccepted(t *testing.T, resp *http.Response, filename string) StartResponse {
	t.Helper()
	body := ReadResponseBody(t, resp)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want %d; body: %s", resp.StatusCode, http.StatusAccepted, body)
	}
	RequireResponseJSONContentType(t, resp)

	var got StartResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}

	id, err := uuid.Parse(got.ID)
	if err != nil {
		t.Fatalf("id = %q, want a UUID: %v", got.ID, err)
	}
	if version := id[6] >> 4; version != 4 {
		t.Errorf("id = %q, version %d, want UUIDv4", got.ID, version)
	}
	if got.Filename != filename {
		t.Errorf("filename = %q, want %q", got.Filename, filename)
	}
	if got.AnalysisState != "INGESTING" {
		t.Errorf("analysis_state = %q, want INGESTING", got.AnalysisState)
	}
	if loc, want := resp.Header.Get("Location"), "/status?analysis_id="+got.ID; loc != want {
		t.Errorf("Location = %q, want %q", loc, want)
	}
	return got
}

// RequireResponseError asserts an error response with status and a body of the
// form {"error": "…"}.
func RequireResponseError(t *testing.T, resp *http.Response, status int) {
	t.Helper()
	body := ReadResponseBody(t, resp)
	if resp.StatusCode != status {
		t.Fatalf("status = %d, want %d; body: %s", resp.StatusCode, status, body)
	}
	RequireResponseJSONContentType(t, resp)

	var got errorResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}
	if got.Error == nil || *got.Error == "" {
		t.Errorf("body = %s, want a non-empty error field", body)
	}
}

// DecodeJSONResponseOK asserts a 200 response with a JSON body, and decodes the
// body into dst.
func DecodeJSONResponseOK(t *testing.T, resp *http.Response, dst any) {
	t.Helper()
	body := ReadResponseBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", resp.StatusCode, http.StatusOK, body)
	}
	RequireResponseJSONContentType(t, resp)
	if err := json.Unmarshal(body, dst); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}
}

// RequireResponseJSONContentType asserts that the media type of resp is JSON.
func RequireResponseJSONContentType(t *testing.T, resp *http.Response) {
	t.Helper()
	ct := resp.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

// ReadResponseBody returns the whole body of resp.
func ReadResponseBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return body
}
