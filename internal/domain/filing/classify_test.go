package filing

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func spec() RuleSpec {
	return RuleSpec{
		Name:          "statement",
		Filename:      `^STATEMENT_(?P<year>\d{4})(?P<month>\d{2})(?P<day>\d{2})\.pdf$`,
		Content:       []string{"Example Bank"},
		Correspondent: "Example Bank",
		DocumentType:  "Statement",
		Tags:          []string{"bank"},
		Title:         "Checking account {period}",
	}
}

func config(t *testing.T, specs ...RuleSpec) Config {
	t.Helper()
	c, err := NewConfig("auto-filed", 120, specs)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func statement(name string) Document {
	return Document{ID: 1, FileName: name, Content: "Example Bank\nChecking account"}
}

func textRule(date, title string) RuleSpec {
	return RuleSpec{
		Name:          "text",
		Content:       []string{`Period: (?:(?P<day>\d+) )?(?P<month>\p{L}+\.?|\d+) (?P<year>\d+)`},
		Correspondent: "Acme Corp",
		DocumentType:  "Payslip",
		Title:         title,
		Date:          date,
	}
}

func TestClassify(t *testing.T) {
	c := config(t, spec())
	got := c.Classify(statement("STATEMENT_20260415.pdf"))
	if got.Reason != "" || !slices.Equal(got.Rules, []string{"statement"}) {
		t.Fatalf("got %+v", got)
	}
	if got.Date != day("2026-04-15") || got.Title != "Checking account 2026-04" {
		t.Fatalf("got %s %q", got.Date, got.Title)
	}
}

func TestNotRecognised(t *testing.T) {
	c := config(t, spec())
	for name, doc := range map[string]Document{
		"file name": statement("other.pdf"),
		"content":   {ID: 1, FileName: "STATEMENT_20260415.pdf", Content: "Another text"},
	} {
		if got := c.Classify(doc); len(got.Rules) != 0 || got.Reason != "" {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func TestAllContentPatternsMustMatch(t *testing.T) {
	s := spec()
	s.Content = []string{"Example Bank", "Savings"}
	if got := config(t, s).Classify(statement("STATEMENT_20260415.pdf")); len(got.Rules) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestAmbiguousEvenWithABadDate(t *testing.T) {
	other := spec()
	other.Name = "other"
	got := config(t, spec(), other).Classify(statement("STATEMENT_20260231.pdf"))
	if got.Reason != Ambiguous || !slices.Equal(got.Rules, []string{"statement", "other"}) {
		t.Fatalf("got %+v", got)
	}
}

func TestDates(t *testing.T) {
	for _, tc := range []struct {
		content, mode, want string
		reason              Reason
	}{
		{content: "Period: 31 02 2026", reason: InvalidDate},
		{content: "Period: 0 05 2026", reason: InvalidDate},
		{content: "Period: 1 13 2026", reason: InvalidDate},
		{content: "Period: 1 Brumaire 2026", reason: InvalidDate},
		{content: "Period: May 2026", reason: InvalidDate}, // no day
		{content: "Period: août 2026", mode: "end_of_month", want: "2026-08-31"},
		{content: "Period: AOUT 2026", mode: "end_of_month", want: "2026-08-31"},
		{content: "Period: August 2026", mode: "end_of_month", want: "2026-08-31"},
		{content: "Period: Févr. 2026", mode: "end_of_month", want: "2026-02-28"},
		{content: "Period: DECEMBRE 2026", mode: "end_of_month", want: "2026-12-31"},
		{content: "Period: sept 2026", mode: "end_of_month", want: "2026-09-30"},
		{content: "Period: February 2028", mode: "end_of_month", want: "2028-02-29"},
		{content: "Period: 31 2 2026", mode: "end_of_month", want: "2026-02-28"}, // day ignored
		{content: "Period: 3 juin 2026", want: "2026-06-03"},
	} {
		got := config(t, textRule(tc.mode, "Payslip {year}-{month}-{day}")).Classify(Document{Content: tc.content})
		if got.Reason != tc.reason {
			t.Errorf("%q: reason %q, want %q", tc.content, got.Reason, tc.reason)
			continue
		}
		if tc.reason == "" && (got.Date != day(tc.want) || got.Title != "Payslip "+tc.want) {
			t.Errorf("%q: got %s %q, want %s", tc.content, got.Date.Format(time.DateOnly), got.Title, tc.want)
		}
	}
}

func TestEveryMonthName(t *testing.T) {
	names := [12]string{
		"janvier January janv jan", "février February févr fév fevr fev feb", "mars March mar",
		"avril April avr apr", "mai May", "juin June jun", "juillet July juil juill jul",
		"août August aug", "septembre September sept sep", "octobre October oct",
		"novembre November nov", "décembre December déc dec",
	}
	c := config(t, textRule("end_of_month", "{month}"))
	for i, list := range names {
		want := time.Date(2026, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC).Format("01")
		for _, n := range strings.Fields(list) {
			for _, form := range []string{n, strings.ToUpper(n)} {
				if got := c.Classify(Document{Content: "Period: " + form + " 2026"}); got.Title != want {
					t.Errorf("%s: got %q %q, want %s", form, got.Title, got.Reason, want)
				}
			}
		}
	}
}

func TestPeriodShiftMovesTheMonth(t *testing.T) {
	s := spec()
	s.PeriodShift = -1
	c := config(t, s)
	for name, want := range map[string]string{
		"STATEMENT_20260115.pdf": "Checking account 2025-12",
		"STATEMENT_20260331.pdf": "Checking account 2026-02",
	} {
		if got := c.Classify(statement(name)); got.Title != want {
			t.Errorf("%s: got %q, want %q", name, got.Title, want)
		}
	}
}

func TestExtraGroups(t *testing.T) {
	s := spec()
	s.Content = []string{`Example Bank(?:\s+account:(?P<account>[^\n]*))?`}
	s.Title = "{account} {period}"
	c := config(t, s)

	doc := statement("STATEMENT_20260415.pdf")
	doc.Content = "Example Bank account:  Holidays  \n"
	if got := c.Classify(doc); got.Title != "Holidays 2026-04" {
		t.Errorf("got %q %q", got.Title, got.Reason)
	}
	doc.Content = "Example Bank"
	if got := c.Classify(doc); got.Reason != MissingTitleValue {
		t.Errorf("missing optional group: got %+v", got)
	}
}

func TestGroupsFromSeveralPatternsAreMerged(t *testing.T) {
	s := spec()
	s.Filename = `^(?P<account>\w+)_(?P<year>\d+)\.pdf$`
	s.Content = []string{`Month (?P<month>\d+)`, `Day (?P<day>\d+)`}
	s.Title = "{account} {year}-{month}-{day}"
	doc := Document{FileName: "Savings_26.pdf", Content: "Month 4, Day 5, then Month 9"} // first match only
	got := config(t, s).Classify(doc)
	if got.Title != "Savings 2026-04-05" {
		t.Errorf("got %q %q", got.Title, got.Reason)
	}
}

func TestYear(t *testing.T) {
	c := config(t, textRule("end_of_month", "{year}"))
	for year, want := range map[string]string{"2026": "2026", "26": "2026", "05": "2005"} {
		if got := c.Classify(Document{Content: "Period: May " + year + "\n"}); got.Title != want {
			t.Errorf("%s: got %q %q", year, got.Title, got.Reason)
		}
	}
	s := textRule("end_of_month", "{year}")
	s.Content = []string{`Period: (?P<month>\w+) (?P<year>\d+)`}
	for _, year := range []string{"6", "026", "20261"} {
		if got := config(t, s).Classify(Document{Content: "Period: May " + year}); got.Reason != InvalidDate {
			t.Errorf("%s: got %+v", year, got)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*RuleSpec)
		want   string
	}{
		"no name":          {func(s *RuleSpec) { s.Name = "" }, "name"},
		"no pattern":       {func(s *RuleSpec) { s.Filename, s.Content = "", nil }, "filename or content"},
		"no correspondent": {func(s *RuleSpec) { s.Correspondent = "" }, "correspondent"},
		"no type":          {func(s *RuleSpec) { s.DocumentType = "" }, "document_type"},
		"no title":         {func(s *RuleSpec) { s.Title = "" }, "title"},
		"empty tag":        {func(s *RuleSpec) { s.Tags = []string{""} }, "tags"},
		"empty pattern":    {func(s *RuleSpec) { s.Content = []string{""} }, "content"},
		"bad filename":     {func(s *RuleSpec) { s.Filename = `secret(` }, "filename: missing closing )"},
		"bad content":      {func(s *RuleSpec) { s.Content = []string{"a", `secret[`} }, "content #2: missing closing ]"},
		"no year":          {func(s *RuleSpec) { s.Filename = `(?P<month>\d)(?P<day>\d)` }, "year"},
		"no month":         {func(s *RuleSpec) { s.Filename = `(?P<year>\d)(?P<day>\d)` }, "month"},
		"no day":           {func(s *RuleSpec) { s.Filename = `(?P<year>\d)(?P<month>\d)` }, "day"},
		"bad placeholder":  {func(s *RuleSpec) { s.Title = "{secret}" }, "title"},
		"group twice":      {func(s *RuleSpec) { s.Content = []string{`(?P<year>\d{4})`} }, "year"},
		"other twice": {func(s *RuleSpec) {
			s.Content = []string{`(?P<secret>a)`, `(?P<secret>b)`}
		}, "group name"},
		"twice in one": {func(s *RuleSpec) { s.Content = []string{`(?P<secret>a)|(?P<secret>b)`} }, "content #1"},
		"bad date":     {func(s *RuleSpec) { s.Date = "secret" }, "date"},
	} {
		s := spec()
		tc.change(&s)
		_, err := NewConfig("auto-filed", 120, []RuleSpec{s})
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}

	s := spec()
	s.Filename, s.Date = `(?P<year>\d{4})(?P<month>\d\d)`, "end_of_month"
	if _, err := NewConfig("auto-filed", 0, []RuleSpec{s}); err != nil {
		t.Errorf("end_of_month without day: %v", err)
	}
	if _, err := NewConfig("auto-filed", 120, []RuleSpec{spec(), spec()}); err == nil {
		t.Error("duplicate name accepted")
	}
	if _, err := NewConfig("", 120, nil); err == nil {
		t.Error("empty auto_tag accepted")
	}
	if _, err := NewConfig("auto-filed", -1, nil); err == nil {
		t.Error("negative max_age_days accepted")
	}
	var bad *RuleError
	_, err := NewConfig("auto-filed", 120, []RuleSpec{{Name: "x"}})
	if !errors.As(err, &bad) || bad.Rule != `"x"` {
		t.Errorf("got %#v", err)
	}
}

func TestTitleBraces(t *testing.T) {
	for _, title := range []string{
		"{foo-bar}", "{ period }", "{Period", "Period}", "{}", "{{period}}", "{period} {", "{pér}",
	} {
		s := spec()
		s.Title = title
		if _, err := NewConfig("auto-filed", 120, []RuleSpec{s}); err == nil || !strings.Contains(err.Error(), "title") {
			t.Errorf("%q: %v", title, err)
		}
	}
	s := spec()
	s.Content = []string{`Example (?P<1st>\w+)`}
	s.Title = "{1st} {period}"
	if got := config(t, s).Classify(statement("STATEMENT_20260415.pdf")); got.Title != "Bank 2026-04" {
		t.Errorf("got %q %q", got.Title, got.Reason)
	}
}

func TestGroupNamedPeriod(t *testing.T) {
	s := spec()
	s.Content = []string{`(?P<period>Bank)`}
	if _, err := NewConfig("auto-filed", 120, []RuleSpec{s}); err == nil || !strings.Contains(err.Error(), "content #1") {
		t.Errorf("got %v", err)
	}
}

func TestTitleTooLong(t *testing.T) {
	s := spec()
	s.Content = []string{`Label (?P<label>.*)`}
	s.Title = "{label}"
	c := config(t, s)
	for n, refused := range map[int]bool{128: false, 129: true} {
		doc := statement("STATEMENT_20260415.pdf")
		doc.Content = "Label " + strings.Repeat("é", n) // characters, not bytes
		got := c.Classify(doc)
		if (got.Reason == "the title is longer than 128 characters") != refused || (got.Title == "") != refused {
			t.Errorf("%d: got %q %q", n, got.Reason, got.Title)
		}
	}
}

// Some PDFs hold "é" as "e" followed by U+0301, which \p{L} does not match.
func TestDecomposedAccents(t *testing.T) {
	const composed, decomposed = "Relevé", "Releve\u0301"
	for _, name := range []string{"fe\u0301vrier", "aou\u0302t", "DE\u0301CEMBRE"} {
		got := config(t, textRule("end_of_month", "Payslip {period}")).Classify(Document{Content: "Period: " + name + " 2026"})
		if len(got.Rules) != 1 || got.Reason != "" {
			t.Errorf("%q: got %+v", name, got)
		}
	}
	for _, pattern := range []string{composed, decomposed} {
		for _, text := range []string{composed, decomposed} {
			s := spec()
			s.Content = []string{pattern}
			s.Filename = `^` + pattern + `_(?P<year>\d{4})(?P<month>\d{2})(?P<day>\d{2})\.pdf$`
			got := config(t, s).Classify(Document{FileName: text + "_20260415.pdf", Content: text})
			if len(got.Rules) != 1 || got.Reason != "" {
				t.Errorf("pattern %q, text %q: got %+v", pattern, text, got)
			}
		}
	}
}
