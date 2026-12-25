package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/tkareine/enron-email-analyzer/internal/domain"
)

const (
	defaultCount = 10
	maxCount     = 100
)

// analysisQuery has the query parameters shared by the endpoints that read
// analyses.
type analysisQuery struct {
	// AnalysisID is nil if the request doesn't select a single analysis.
	AnalysisID *domain.AnalysisID
	Count      int
}

// parseAnalysisQuery returns the query parameters of r. The message of the
// returned error is meant for the API client.
func parseAnalysisQuery(r *http.Request) (analysisQuery, error) {
	// Unlike r.URL.Query, ParseQuery reports malformed parameters.
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return analysisQuery{}, errors.New("malformed query string")
	}
	count, err := parseCount(params)
	if err != nil {
		return analysisQuery{}, err
	}
	query := analysisQuery{Count: count}
	if params.Has("analysis_id") {
		analysisID, err := domain.ParseAnalysisID(params.Get("analysis_id"))
		if err != nil {
			return analysisQuery{}, errors.New("analysis_id must be a UUID")
		}
		query.AnalysisID = &analysisID
	}
	return query, nil
}

// parseCount returns the count query parameter, or its default value if
// it's missing.
func parseCount(params url.Values) (int, error) {
	if !params.Has("count") {
		return defaultCount, nil
	}
	count, err := strconv.Atoi(params.Get("count"))
	if err != nil || count < 1 || count > maxCount {
		return 0, fmt.Errorf("count must be an integer between 1 and %d", maxCount)
	}
	return count, nil
}
