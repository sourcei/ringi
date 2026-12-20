package page

import (
	"testing"

	"github.com/google/uuid"
)

func TestPageRoundTrip(t *testing.T) {
	r, err := Parse(nil, nil)
	if err != nil || r.Limit != DefaultLimit || r.After != nil {
		t.Fatalf("defaults: %+v %v", r, err)
	}
	big := 10000
	if r, _ := Parse(nil, &big); r.Limit != MaxLimit {
		t.Fatalf("limit not capped: %d", r.Limit)
	}
	two := 2
	r, _ = Parse(nil, &two)
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	rows, next := Trim(r, ids, func(id uuid.UUID) (string, uuid.UUID) { return "k", id })
	if len(rows) != 2 || next == nil {
		t.Fatalf("trim: %d %v", len(rows), next)
	}
	r2, err := Parse(next, &two)
	if err != nil || r2.After.ID != ids[1] || r2.After.Key != "k" {
		t.Fatalf("cursor: %+v %v", r2.After, err)
	}
	bad := "not-a-cursor!"
	if _, err := Parse(&bad, nil); err == nil {
		t.Fatal("bad cursor accepted")
	}
	if _, next := Trim(r, ids[:2], func(id uuid.UUID) (string, uuid.UUID) { return "k", id }); next != nil {
		t.Fatal("next cursor on last page")
	}
}
