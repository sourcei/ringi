package timesheet

import (
	"strings"
	"testing"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/timesheet/store"
)

func TestTodoStatus(t *testing.T) {
	today := civil.New(2026, 3, 4)
	yesterday, tomorrow := today.AddDays(-1), today.AddDays(1)
	now := time.Now()
	cases := []struct {
		name string
		row  store.GetTodoRow
		want string
	}{
		{"no due date", store.GetTodoRow{}, TodoOpen},
		{"due today", store.GetTodoRow{DueDate: &today}, TodoOpen},
		{"due tomorrow", store.GetTodoRow{DueDate: &tomorrow}, TodoOpen},
		{"past due", store.GetTodoRow{DueDate: &yesterday}, TodoOverdue},
		{"done beats overdue", store.GetTodoRow{DueDate: &yesterday, DoneAt: &now}, TodoDone},
	}
	for _, c := range cases {
		if got := todoStatus(c.row, today); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestNoteWith(t *testing.T) {
	s := func(v string) *string { return &v }
	if got := *noteWith(nil, "Fix bug"); got != "Fix bug" {
		t.Errorf("empty note: %q", got)
	}
	if got := *noteWith(s(""), "Fix bug"); got != "Fix bug" {
		t.Errorf("blank note: %q", got)
	}
	if got := *noteWith(s("standup"), "Fix bug"); got != "standup; Fix bug" {
		t.Errorf("append: %q", got)
	}
	if got := *noteWith(s("standup; Fix bug"), "Fix bug"); got != "standup; Fix bug" {
		t.Errorf("no repeat: %q", got)
	}
	if got := *noteWith(s(strings.Repeat("é", 499)), "Fix bug"); len([]rune(got)) != 500 {
		t.Errorf("capped at 500 characters: %d", len([]rune(got)))
	}
}
