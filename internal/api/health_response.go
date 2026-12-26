package api

// healthResponse is the body of a successful health check.
type healthResponse struct {
	Status string `json:"status"`
}
