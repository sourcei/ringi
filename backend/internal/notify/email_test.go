package notify

import (
	"strings"
	"testing"
)

func TestRenderEveryKind(t *testing.T) {
	for _, k := range Kinds {
		subject, body, err := Render("en", k, map[string]string{"request_type": "leave", "employee_name": "Eve", "comment": "No cover"}, "https://hr.example/inbox")
		if err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		if subject == "" || !strings.Contains(body, "https://hr.example/inbox") || strings.Contains(subject+body, "{{") {
			t.Errorf("%s: %q / %q", k, subject, body)
		}
	}
	s, _, _ := Render("en", "approval.task_assigned", map[string]string{"request_type": "leave", "employee_name": "Eve"}, "")
	if s != "Eve's leave request needs your approval" {
		t.Errorf("subject %q", s)
	}
	// Unknown locales fall back to English; unknown request types read naturally.
	s, _, err := Render("fr-CA", "approval.approved", map[string]string{"request_type": "new_thing"}, "")
	if err != nil || s != "Your new thing was approved" {
		t.Errorf("fallback %q %v", s, err)
	}
}
