package dotenv

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	in := "\ufeff# comment\n\nA=plain\nexport B=exported\nC=\"dq \\\"x\\\" \\n end\" # note\nD='sq $HOME \\n'\nE=value # trailing\nF=a#b\nG=\nH = spaced \n"
	got, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"A": "plain", "B": "exported", "C": "dq \"x\" \n end", "D": `sq $HOME \n`,
		"E": "value", "F": "a#b", "G": "", "H": "spaced",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d keys %v, want %d", len(got), got, len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{"NOEQUALS", "1A=x", "A-B=x", `A="open`, "A='open", `A="x" junk`} {
		if _, err := Parse(strings.NewReader(in)); err == nil {
			t.Errorf("%q: want error", in)
		}
	}
}

func TestParseErrorHidesValue(t *testing.T) {
	_, err := Parse(strings.NewReader(`SECRET="s3cr3t`))
	if err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("error must not contain the value: %v", err)
	}
}

func TestApplyKeepsExisting(t *testing.T) {
	env := map[string]string{"A": "from-env", "EMPTY": ""}
	set := map[string]string{}
	applied, err := Apply(map[string]string{"A": "file", "B": "file", "EMPTY": "file"},
		func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		func(k, v string) error { set[k] = v; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || set["B"] != "file" || set["A"] != "" || set["EMPTY"] != "" {
		t.Fatalf("applied %v set %v", applied, set)
	}
}
