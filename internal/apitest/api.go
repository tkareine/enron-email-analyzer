package apitest

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tkareine/enron-email-analyzer/internal/fixture"
)

func MakeRequestBody(t *testing.T, filename string) string {
	t.Helper()
	b, err := json.Marshal(map[string]string{"filename": filename})
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}
	return string(b)
}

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

// RequestPostStart sends POST /start. An empty contentType omits the
// Content-Type header.
func RequestPostStart(t *testing.T, env *TestEnv, contentType, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, env.Server.URL+"/start", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := env.Server.Client().Do(req)
	if err != nil {
		t.Fatalf("POST /start: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func RequestPostStartWithFilename(t *testing.T, env *TestEnv, filename string) *http.Response {
	return RequestPostStart(t, env, "application/json", MakeRequestBody(t, filename))
}

// StartAnalysis starts an analysis of filename with POST /start, and returns
// the id of the analysis.
func StartAnalysis(t *testing.T, env *TestEnv, filename string) uuid.UUID {
	t.Helper()
	started := RequirePostStartResponseAccepted(t, RequestPostStartWithFilename(t, env, filename), filename)
	id, err := uuid.Parse(started.ID)
	if err != nil {
		t.Fatalf("uuid.Parse(%q): %v", started.ID, err)
	}
	return id
}

// StartResponse is the body of an accepted POST /start response.
type StartResponse struct {
	ID            string `json:"id"`
	Filename      string `json:"filename"`
	AnalysisState string `json:"analysis_state"`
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
	if got.AnalysisState != "ANALYZING" {
		t.Errorf("analysis_state = %q, want ANALYZING", got.AnalysisState)
	}
	if loc, want := resp.Header.Get("Location"), "/status?analysis_id="+got.ID; loc != want {
		t.Errorf("Location = %q, want %q", loc, want)
	}
	return got
}

// RequestGetTopSenders sends GET /top-senders. A non-empty query starts with
// "?".
func RequestGetTopSenders(t *testing.T, env *TestEnv, query string) *http.Response {
	t.Helper()
	return RequestGet(t, env, "/top-senders"+query)
}

type errorResponse struct {
	Error *string `json:"error"`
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

// ReadResponseBody returns the whole body of resp.
func ReadResponseBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return body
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

type GetStatusResponse struct {
	Analyses []StatusAnalysis `json:"analyses"`
}

type StatusAnalysis struct {
	ID                string  `json:"id"`
	Filename          string  `json:"filename"`
	AnalysisState     string  `json:"analysis_state"`
	MessagesProcessed int64   `json:"messages_processed"`
	MessagesSkipped   int64   `json:"messages_skipped"`
	Error             *string `json:"error"`
	CreatedAt         string  `json:"created_at"`
	FinishedAt        *string `json:"finished_at"`
}

// RequestGetStatus sends GET /status. A non-empty query starts with "?".
func RequestGetStatus(t *testing.T, env *TestEnv, query string) *http.Response {
	t.Helper()
	return RequestGet(t, env, "/status"+query)
}

// RequireGetStatusResponseOK asserts a 200 response, and returns its body.
func RequireGetStatusResponseOK(t *testing.T, resp *http.Response) GetStatusResponse {
	t.Helper()
	var got GetStatusResponse
	DecodeJSONResponseOK(t, resp, &got)
	return got
}

// WaitForAnalysisToFinish polls GET /status until the analysis id is no
// longer in the ANALYZING state, and returns its status.
func WaitForAnalysisToFinish(t *testing.T, env *TestEnv, id uuid.UUID) StatusAnalysis {
	t.Helper()
	const timeout = 5 * time.Second
	deadline := time.Now().Add(timeout)
	for {
		got := RequireGetStatusResponseOK(t, RequestGetStatus(t, env, "?analysis_id="+id.String()))
		if len(got.Analyses) != 1 {
			t.Fatalf("number of analyses = %d, want 1", len(got.Analyses))
		}
		if got.Analyses[0].AnalysisState != "ANALYZING" {
			return got.Analyses[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("analysis_state = ANALYZING for %s after the analysis was accepted, want the job to finish", timeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type getTopSendersResponse struct {
	AnalysisID string      `json:"analysis_id"`
	Filename   string      `json:"filename"`
	Senders    []topSender `json:"senders"`
}

type topSender struct {
	Sender       string `json:"sender"`
	MessageCount int64  `json:"message_count"`
}

// RequireTopSendersResponse asserts a 200 response for analysis, having
// exactly the senders of want, in order. It compares the bodies as generic
// JSON values, so that a null list differs from an empty one.
func RequireTopSendersResponse(t *testing.T, resp *http.Response, analysis fixture.Analysis, want ...fixture.AnalysisSender) {
	t.Helper()
	var got any
	DecodeJSONResponseOK(t, resp, &got)

	wantBody := getTopSendersResponse{
		AnalysisID: analysis.ID.String(),
		Filename:   analysis.Filename,
		Senders:    []topSender{},
	}
	for _, s := range want {
		wantBody.Senders = append(wantBody.Senders, topSender{Sender: s.Sender, MessageCount: s.MessageCount})
	}
	wantJSON, err := json.Marshal(wantBody)
	if err != nil {
		t.Fatalf("marshal wanted body: %v", err)
	}
	var wantValue any
	if err := json.Unmarshal(wantJSON, &wantValue); err != nil {
		t.Fatalf("decode wanted body: %v", err)
	}

	if !reflect.DeepEqual(got, wantValue) {
		t.Errorf("body = %v\nwant %v", got, wantValue)
	}
}

type errorAnalysisNotCompletedResponse struct {
	Error         *string `json:"error"`
	AnalysisState *string `json:"analysis_state"`
}

// RequireErrorAnalysisNotCompletedResponse asserts a 409 response having an error
// message and the state of the analysis.
func RequireErrorAnalysisNotCompletedResponse(t *testing.T, resp *http.Response, state string) {
	t.Helper()
	body := ReadResponseBody(t, resp)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body: %s", resp.StatusCode, http.StatusConflict, body)
	}
	RequireResponseJSONContentType(t, resp)

	var got errorAnalysisNotCompletedResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}
	if got.Error == nil || *got.Error == "" {
		t.Errorf("body = %s, want a non-empty error field", body)
	}
	if got.AnalysisState == nil || *got.AnalysisState != state {
		t.Errorf("body = %s, want analysis_state %q", body, state)
	}
}

func RequireHealthResponseOK(t *testing.T, resp *http.Response) {
	t.Helper()
	var got any
	DecodeJSONResponseOK(t, resp, &got)

	want := map[string]any{"status": "ok"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %v, want %v", got, want)
	}
}
