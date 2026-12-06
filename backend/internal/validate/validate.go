// Package validate checks and normalises every piece of client input before
// it reaches MongoDB or Redis. Each Validate method mutates the struct into
// its canonical form (trimmed, lower-cased email, defaults filled) and
// returns field-level errors the frontend can show next to inputs.
package validate

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pulsepoll/backend/internal/models"
)

type Errors map[string]string

const (
	MaxNameLen        = 50
	MaxEmailLen       = 254
	MinPasswordLen    = 8
	MaxPasswordBytes  = 72 // bcrypt silently truncates beyond this
	MinQuestionLen    = 3
	MaxQuestionLen    = 200
	MinOptions        = 2
	MaxOptions        = 10
	MaxOptionLen      = 100
	MaxDurationMinute = 30 * 24 * 60
)

var (
	pollIDRe   = regexp.MustCompile(`^[A-Za-z0-9]{8}$`)
	optionIDRe = regexp.MustCompile(`^[A-Za-z0-9]{6}$`)
)

func PollID(s string) bool   { return pollIDRe.MatchString(s) }
func OptionID(s string) bool { return optionIDRe.MatchString(s) }

// cleanText trims, collapses runs of whitespace (including newlines) into a
// single space and reports whether any other control characters remain.
func cleanText(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	for _, r := range s {
		if unicode.IsControl(r) {
			return s, false
		}
	}
	return s, utf8.ValidString(s)
}

type Signup struct {
	Name     string
	Email    string
	Password string
}

func (in *Signup) Validate() Errors {
	errs := Errors{}

	name, ok := cleanText(in.Name)
	in.Name = name
	switch n := utf8.RuneCountInString(name); {
	case !ok:
		errs["name"] = "Name contains invalid characters"
	case n == 0:
		errs["name"] = "Name is required"
	case n > MaxNameLen:
		errs["name"] = fmt.Sprintf("Name must be at most %d characters", MaxNameLen)
	}

	in.Email = normalizeEmail(in.Email)
	if msg := checkEmail(in.Email); msg != "" {
		errs["email"] = msg
	}

	switch {
	case utf8.RuneCountInString(in.Password) < MinPasswordLen:
		errs["password"] = fmt.Sprintf("Password must be at least %d characters", MinPasswordLen)
	case len(in.Password) > MaxPasswordBytes:
		errs["password"] = fmt.Sprintf("Password must be at most %d bytes", MaxPasswordBytes)
	case !hasLetterAndDigit(in.Password):
		errs["password"] = "Password must contain at least one letter and one number"
	}
	return errs
}

type Login struct {
	Email    string
	Password string
}

func (in *Login) Validate() Errors {
	errs := Errors{}
	in.Email = normalizeEmail(in.Email)
	if in.Email == "" || len(in.Email) > MaxEmailLen {
		errs["email"] = "Enter your email"
	}
	if in.Password == "" || len(in.Password) > MaxPasswordBytes {
		errs["password"] = "Enter your password"
	}
	return errs
}

type Poll struct {
	Question          string
	Options           []string
	ResultsVisibility string
	DurationMinutes   int
}

func (in *Poll) Validate() Errors {
	errs := Errors{}

	q, ok := cleanText(in.Question)
	in.Question = q
	switch n := utf8.RuneCountInString(q); {
	case !ok:
		errs["question"] = "Question contains invalid characters"
	case n < MinQuestionLen:
		errs["question"] = fmt.Sprintf("Question must be at least %d characters", MinQuestionLen)
	case n > MaxQuestionLen:
		errs["question"] = fmt.Sprintf("Question must be at most %d characters", MaxQuestionLen)
	}

	if len(in.Options) < MinOptions || len(in.Options) > MaxOptions {
		errs["options"] = fmt.Sprintf("Provide between %d and %d options", MinOptions, MaxOptions)
	} else {
		seen := make(map[string]int, len(in.Options))
		for i, raw := range in.Options {
			key := fmt.Sprintf("options.%d", i)
			opt, ok := cleanText(raw)
			in.Options[i] = opt
			switch n := utf8.RuneCountInString(opt); {
			case !ok:
				errs[key] = "Option contains invalid characters"
				continue
			case n == 0:
				errs[key] = "Option cannot be empty"
				continue
			case n > MaxOptionLen:
				errs[key] = fmt.Sprintf("Option must be at most %d characters", MaxOptionLen)
				continue
			}
			fold := strings.ToLower(opt)
			if j, dup := seen[fold]; dup {
				errs[key] = fmt.Sprintf("Duplicate of option %d", j+1)
				continue
			}
			seen[fold] = i
		}
	}

	if in.ResultsVisibility == "" {
		in.ResultsVisibility = models.VisibilityAlways
	}
	if in.ResultsVisibility != models.VisibilityAlways && in.ResultsVisibility != models.VisibilityAfterVote {
		errs["resultsVisibility"] = "Must be 'always' or 'after_vote'"
	}

	if in.DurationMinutes < 0 || in.DurationMinutes > MaxDurationMinute {
		errs["durationMinutes"] = "Duration must be between 0 (no limit) and 30 days"
	}
	return errs
}

func Status(s string) bool { return s == models.StatusOpen || s == models.StatusClosed }

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func checkEmail(e string) string {
	if e == "" {
		return "Email is required"
	}
	if len(e) > MaxEmailLen {
		return "Email is too long"
	}
	addr, err := mail.ParseAddress(e)
	// ParseAddress accepts "Name <a@b>" forms; insist on a bare address with a dotted domain.
	if err != nil || addr.Address != e || !strings.Contains(e[strings.LastIndex(e, "@")+1:], ".") {
		return "Enter a valid email address"
	}
	return ""
}

func hasLetterAndDigit(s string) bool {
	var letter, digit bool
	for _, r := range s {
		letter = letter || unicode.IsLetter(r)
		digit = digit || unicode.IsDigit(r)
	}
	return letter && digit
}
