package filing

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// RuleSpec is a rule as the user writes it.
type RuleSpec struct {
	Name          string
	Filename      string
	Content       []string
	Correspondent string
	DocumentType  string
	Tags          []string
	Title         string
	Date          string
	PeriodShift   int
}

// Rule is a validated rule. Only NewConfig builds one.
type Rule struct {
	name          string
	filename      *regexp.Regexp // nil when the rule does not look at the file name
	content       []*regexp.Regexp
	correspondent string
	documentType  string
	tags          []string
	title         string
	endOfMonth    bool
	periodShift   int
}

// Config is a validated rules file.
type Config struct {
	autoTag    string
	maxAgeDays int
	rules      []Rule
}

// RuleError is an invalid rule. It never carries the content of the rule: error messages may be
// shipped to third parties.
type RuleError struct {
	Rule    string // quoted name, or position when there is no usable name
	Problem string
}

func (e *RuleError) Error() string { return "rule " + e.Rule + ": " + e.Problem }

func NewConfig(autoTag string, maxAgeDays int, specs []RuleSpec) (Config, error) {
	if autoTag == "" {
		return Config{}, errors.New("auto_tag is required")
	}
	if maxAgeDays < 0 {
		return Config{}, errors.New("max_age_days must not be negative")
	}
	c := Config{autoTag: autoTag, maxAgeDays: maxAgeDays}
	names := map[string]bool{}
	for i, s := range specs {
		id := fmt.Sprintf("%q", s.Name)
		if s.Name == "" {
			id = fmt.Sprintf("#%d", i+1)
		}
		r, err := newRule(s)
		if err == nil && names[s.Name] {
			err = errors.New("duplicate name")
		}
		if err != nil {
			return Config{}, &RuleError{Rule: id, Problem: err.Error()}
		}
		names[s.Name] = true
		c.rules = append(c.rules, r)
	}
	return c, nil
}

// \w+ is every name a group can have.
var placeholder = regexp.MustCompile(`\{(\w+)\}`)

func newRule(s RuleSpec) (Rule, error) {
	for _, required := range []struct{ field, value string }{
		{"name", s.Name},
		{"correspondent", s.Correspondent},
		{"document_type", s.DocumentType},
		{"title", s.Title},
	} {
		if required.value == "" {
			return Rule{}, fmt.Errorf("missing %s", required.field)
		}
	}
	if slices.Contains(s.Tags, "") {
		return Rule{}, errors.New("tags: empty name")
	}
	if s.Filename == "" && len(s.Content) == 0 {
		return Rule{}, errors.New("needs filename or content")
	}
	r := Rule{
		name:          s.Name,
		correspondent: s.Correspondent,
		documentType:  s.DocumentType,
		tags:          s.Tags,
		title:         s.Title,
		periodShift:   s.PeriodShift,
	}
	groups := map[string]bool{}
	var err error
	if s.Filename != "" {
		if r.filename, err = compile("filename", s.Filename, groups); err != nil {
			return Rule{}, err
		}
	}
	for i, pattern := range s.Content {
		re, err := compile(fmt.Sprintf("content #%d", i+1), pattern, groups)
		if err != nil {
			return Rule{}, err
		}
		r.content = append(r.content, re)
	}

	switch s.Date {
	case "":
	case "end_of_month":
		r.endOfMonth = true
	default:
		return Rule{}, errors.New(`date: the only accepted value is "end_of_month"`)
	}

	required := []string{"year", "month"}
	if !r.endOfMonth {
		required = append(required, "day")
	}
	for _, g := range required {
		if !groups[g] {
			return Rule{}, fmt.Errorf("no pattern has a (?P<%s>...) group", g)
		}
	}
	// A mistyped placeholder would end up as written in the title.
	if strings.ContainsAny(placeholder.ReplaceAllString(r.title, ""), "{}") {
		return Rule{}, errors.New("title: a brace that is not part of a {placeholder}")
	}
	for _, m := range placeholder.FindAllStringSubmatch(r.title, -1) {
		switch name := m[1]; name {
		case "period", "year", "month", "day":
		default:
			if !groups[name] {
				return Rule{}, errors.New("title: a {placeholder} matches no (?P<name>...) group")
			}
		}
	}
	return r, nil
}

// compile adds the group names of the pattern to groups, where each may appear only once.
func compile(field, pattern string, groups map[string]bool) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, fmt.Errorf("%s: empty pattern", field)
	}
	re, err := regexp.Compile(norm.NFC.String(pattern))
	if err != nil {
		reason := "invalid regular expression"
		var se *syntax.Error
		if errors.As(err, &se) {
			reason = se.Code.String()
		}
		return nil, fmt.Errorf("%s: %s", field, reason)
	}
	for _, name := range re.SubexpNames() {
		if name == "" {
			continue
		}
		if name == "period" {
			return nil, fmt.Errorf("%s: a group cannot be named period, {period} comes from the date", field)
		}
		if groups[name] {
			shown := "a group name"
			if slices.Contains([]string{"year", "month", "day"}, name) {
				shown = "group " + name
			}
			return nil, fmt.Errorf("%s: %s is used twice in the rule", field, shown)
		}
		groups[name] = true
	}
	return re, nil
}
