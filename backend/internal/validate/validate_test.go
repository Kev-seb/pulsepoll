package validate

import (
	"strings"
	"testing"
)

func TestPollValidate(t *testing.T) {
	cases := []struct {
		name    string
		in      Poll
		wantErr string // field expected to fail, "" means valid
	}{
		{"valid", Poll{Question: "  Best   language? ", Options: []string{"Go", "Rust"}}, ""},
		{"short question", Poll{Question: "Hi", Options: []string{"a", "b"}}, "question"},
		{"long question", Poll{Question: strings.Repeat("x", 201), Options: []string{"a", "b"}}, "question"},
		{"one option", Poll{Question: "Pick one", Options: []string{"a"}}, "options"},
		{"eleven options", Poll{Question: "Pick one", Options: make([]string, 11)}, "options"},
		{"blank option", Poll{Question: "Pick one", Options: []string{"a", "   "}}, "options.1"},
		{"dup option", Poll{Question: "Pick one", Options: []string{"Yes", " yes "}}, "options.1"},
		{"control char", Poll{Question: "Pick\x00one", Options: []string{"a", "b"}}, "question"},
		{"bad visibility", Poll{Question: "Pick one", Options: []string{"a", "b"}, ResultsVisibility: "never"}, "resultsVisibility"},
		{"negative duration", Poll{Question: "Pick one", Options: []string{"a", "b"}, DurationMinutes: -5}, "durationMinutes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := tc.in.Validate()
			if tc.wantErr == "" && len(errs) > 0 {
				t.Fatalf("expected valid, got %v", errs)
			}
			if tc.wantErr != "" {
				if _, ok := errs[tc.wantErr]; !ok {
					t.Fatalf("expected error on %q, got %v", tc.wantErr, errs)
				}
			}
		})
	}
}

func TestPollNormalises(t *testing.T) {
	p := Poll{Question: "  Best \n language? ", Options: []string{" Go ", "Rust"}}
	if errs := p.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	if p.Question != "Best language?" || p.Options[0] != "Go" || p.ResultsVisibility != "always" {
		t.Fatalf("not normalised: %+v", p)
	}
}

func TestSignupValidate(t *testing.T) {
	ok := Signup{Name: "Ada", Email: " Ada@Example.COM ", Password: "hunter22"}
	if errs := ok.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	if ok.Email != "ada@example.com" {
		t.Fatalf("email not normalised: %q", ok.Email)
	}

	bad := []Signup{
		{Name: "", Email: "a@b.co", Password: "hunter22"},
		{Name: "Ada", Email: "not-an-email", Password: "hunter22"},
		{Name: "Ada", Email: "Ada <a@b.co>", Password: "hunter22"},
		{Name: "Ada", Email: "a@localhost", Password: "hunter22"},
		{Name: "Ada", Email: "a@b.co", Password: "short1"},
		{Name: "Ada", Email: "a@b.co", Password: "nodigitshere"},
		{Name: "Ada", Email: "a@b.co", Password: strings.Repeat("a1", 40)},
	}
	for i, s := range bad {
		if errs := s.Validate(); len(errs) == 0 {
			t.Errorf("case %d: expected errors for %+v", i, s)
		}
	}
}

func TestIDs(t *testing.T) {
	if !PollID("abcD1234") || PollID("abc") || PollID("abcd123$") || PollID("../../etc") {
		t.Fatal("PollID validation wrong")
	}
	if !OptionID("aB3xYz") || OptionID("aB3xYz1") {
		t.Fatal("OptionID validation wrong")
	}
}
