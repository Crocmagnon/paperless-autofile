package filing

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The length Paperless-ngx accepts for a title, in characters.
const maxTitleLength = 128

// Reason says why a document that matched is not filed. It is safe to log.
type Reason string

const (
	Ambiguous         Reason = "several rules match"
	InvalidDate       Reason = "no valid date in the captured groups"
	MissingTitleValue Reason = "the title uses a group that did not match"
	TooFarFromAdded   Reason = "date too far from the date added"
	TitleTooLong      Reason = "the title is longer than 128 characters"
	// ChangedSinceListed is only met while filing: someone else got there first.
	ChangedSinceListed Reason = "changed or left the inbox during the run"
)

// Outcome is what the rules say about a document. No rule in Rules means it is not recognised.
// Date and Title are only set when Reason is empty.
type Outcome struct {
	Rules  []string
	Reason Reason
	Date   time.Time
	Title  string
	rule   Rule
}

func (o Outcome) recognised() bool { return len(o.Rules) > 0 && o.Reason == "" }

// Classify applies the rules to a document. It ignores max_age_days.
func (c Config) Classify(doc Document) Outcome {
	doc.FileName, doc.Content = norm.NFC.String(doc.FileName), norm.NFC.String(doc.Content)
	var o Outcome
	var groups map[string]string
	for _, r := range c.rules {
		if found, ok := r.match(doc); ok {
			o.Rules = append(o.Rules, r.name)
			o.rule, groups = r, found
		}
	}
	switch len(o.Rules) {
	case 0:
		return o
	case 1:
		o.Date, o.Title, o.Reason = o.rule.apply(groups)
	default:
		o.Reason = Ambiguous
	}
	return o
}

// match returns the named groups captured by the first match of each pattern, if all match.
func (r Rule) match(doc Document) (map[string]string, bool) {
	groups := map[string]string{}
	if r.filename != nil && !capture(r.filename, doc.FileName, groups) {
		return nil, false
	}
	for _, re := range r.content {
		if !capture(re, doc.Content, groups) {
			return nil, false
		}
	}
	return groups, true
}

func capture(re *regexp.Regexp, text string, groups map[string]string) bool {
	m := re.FindStringSubmatchIndex(text)
	if m == nil {
		return false
	}
	for i, name := range re.SubexpNames() {
		if name == "" || m[2*i] < 0 {
			continue
		}
		if v := strings.TrimSpace(text[m[2*i]:m[2*i+1]]); v != "" {
			groups[name] = v
		}
	}
	return true
}

func (r Rule) apply(groups map[string]string) (time.Time, string, Reason) {
	date, ok := r.date(groups)
	if !ok {
		return time.Time{}, "", InvalidDate
	}

	// Months since year 0, so that shifting never overflows into the next month.
	period := date.Year()*12 + int(date.Month()) - 1 + r.periodShift
	missing := false
	title := placeholder.ReplaceAllStringFunc(r.title, func(p string) string {
		switch name := p[1 : len(p)-1]; name {
		case "period":
			return fmt.Sprintf("%04d-%02d", period/12, period%12+1)
		case "year":
			return date.Format("2006")
		case "month":
			return date.Format("01")
		case "day":
			return date.Format("02")
		default:
			v, ok := groups[name]
			missing = missing || !ok
			return v
		}
	})
	if missing {
		return time.Time{}, "", MissingTitleValue
	}
	if utf8.RuneCountInString(title) > maxTitleLength {
		return time.Time{}, "", TitleTooLong
	}
	return date, title, ""
}

func (r Rule) date(groups map[string]string) (time.Time, bool) {
	year, ok := parseYear(groups["year"])
	if !ok {
		return time.Time{}, false
	}
	month, ok := parseMonth(groups["month"])
	if !ok {
		return time.Time{}, false
	}
	if r.endOfMonth {
		// Day 0 of the next month is the last day of this one.
		return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC), true
	}
	day, err := strconv.Atoi(groups["day"])
	if err != nil {
		return time.Time{}, false
	}
	date := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return date, date.Day() == day && date.Month() == month
}

// parseYear accepts four digits, or two for a year of this century.
func parseYear(s string) (int, bool) {
	if len(s) != 2 && len(s) != 4 {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0, false
	}
	if len(s) == 2 {
		n += 2000
	}
	return int(n), true
}
