package report

import "testing"

func TestFormatDays(t *testing.T) {
	for in, want := range map[int64]string{0: "0", 100: "1", 150: "1.5", 1250: "12.5", 1205: "12.05", -50: "-0.5", -1800: "-18"} {
		if got := formatDays(in); got != want {
			t.Errorf("formatDays(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestSafeCell(t *testing.T) {
	for in, want := range map[string]string{"": "", "Eve": "Eve", "=1+1": "'=1+1", "+44": "'+44", "-2": "'-2", "@SUM(A1)": "'@SUM(A1)", "\tx": "'\tx", "a=b": "a=b"} {
		if got := safeCell(in); got != want {
			t.Errorf("safeCell(%q) = %q, want %q", in, got, want)
		}
	}
}
