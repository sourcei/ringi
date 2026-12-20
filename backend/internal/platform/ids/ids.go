// Package ids generates identifiers. All primary keys are UUIDv7 so that they
// sort roughly by creation time, which keeps B-tree inserts local.
package ids

import "github.com/google/uuid"

// New returns a new UUIDv7. It panics only if the system random source fails.
func New() uuid.UUID {
	return uuid.Must(uuid.NewV7())
}
