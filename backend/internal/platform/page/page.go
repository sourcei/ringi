// Package page implements opaque keyset cursors for list endpoints.
//
// A cursor encodes the sort key and id of the last row on a page. Queries
// fetch limit+1 rows ordered by (key, id) and filter (key, id) > cursor.
package page

import (
	"encoding/base64"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// DefaultLimit and MaxLimit bound page sizes.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// ErrBadCursor is returned for malformed cursors.
var ErrBadCursor = problem.New(http.StatusBadRequest, "invalid_cursor", "The page cursor is invalid")

// Cursor is a decoded position.
type Cursor struct {
	Key string    `json:"k"`
	ID  uuid.UUID `json:"i"`
}

// Request is a decoded page request.
type Request struct {
	After *Cursor
	Limit int
}

// Parse decodes the cursor and limit query parameters.
func Parse(cursor *string, limit *int) (Request, error) {
	r := Request{Limit: DefaultLimit}
	if limit != nil && *limit > 0 {
		r.Limit = min(*limit, MaxLimit)
	}
	if cursor == nil || *cursor == "" {
		return r, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(*cursor)
	if err != nil {
		return r, ErrBadCursor
	}
	var c Cursor
	if err := json.Unmarshal(raw, &c); err != nil || c.ID == uuid.Nil {
		return r, ErrBadCursor
	}
	r.After = &c
	return r, nil
}

// AfterKey returns the cursor key and id as query arguments (zero values when
// starting from the beginning; queries treat a nil id as "no cursor").
func (r Request) AfterKey() (string, *uuid.UUID) {
	if r.After == nil {
		return "", nil
	}
	return r.After.Key, &r.After.ID
}

// Fetch is the number of rows to request (one extra to detect a next page).
func (r Request) Fetch() int32 { return int32(r.Limit + 1) }

// Trim cuts rows to the page size and returns the next cursor, if any.
func Trim[T any](r Request, rows []T, key func(T) (string, uuid.UUID)) ([]T, *string) {
	if len(rows) <= r.Limit {
		return rows, nil
	}
	rows = rows[:r.Limit]
	k, id := key(rows[len(rows)-1])
	b, _ := json.Marshal(Cursor{Key: k, ID: id})
	s := base64.RawURLEncoding.EncodeToString(b)
	return rows, &s
}
