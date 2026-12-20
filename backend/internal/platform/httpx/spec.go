package httpx

import (
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

// OperationSet is a set of operations keyed by "METHOD /full/route/pattern".
type OperationSet map[string]bool

// Contains reports whether the request's matched route is in the set.
func (s OperationSet) Contains(r *http.Request) bool {
	rc := chi.RouteContext(r.Context())
	if rc == nil {
		return false
	}
	return s[r.Method+" "+rc.RoutePattern()]
}

// Operations returns the operations in doc (mounted under prefix) for which
// pred returns true.
func Operations(doc *openapi3.T, prefix string, pred func(op *openapi3.Operation) bool) OperationSet {
	set := OperationSet{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if pred(op) {
				set[method+" "+prefix+path] = true
			}
		}
	}
	return set
}

// IsPublic reports whether an operation explicitly opts out of authentication
// with `security: []`. Operations without an explicit list inherit the global
// requirement and are therefore protected.
func IsPublic(op *openapi3.Operation) bool {
	return op.Security != nil && len(*op.Security) == 0
}

// IsIdempotencyExempt reports whether an operation sets x-idempotency-exempt.
func IsIdempotencyExempt(op *openapi3.Operation) bool {
	v, ok := op.Extensions["x-idempotency-exempt"].(bool)
	return ok && v
}
