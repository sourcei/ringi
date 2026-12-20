package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Check is a named readiness dependency check.
type Check struct {
	Name string
	Fn   func(context.Context) error
}

// Liveness always returns 200 while the process can serve HTTP.
func Liveness(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// Readiness returns 200 only when every dependency check passes.
func Readiness(checks ...Check) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		result := map[string]string{}
		status := http.StatusOK
		for _, c := range checks {
			if err := c.Fn(ctx); err != nil {
				result[c.Name] = "unavailable"
				status = http.StatusServiceUnavailable
			} else {
				result[c.Name] = "ok"
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusText(status), "checks": result})
	}
}
