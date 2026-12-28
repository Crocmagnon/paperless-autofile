package filing

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type fakeStore struct {
	catalog Catalog
	inbox   []Document
	filed   []Document
	updates map[int]Update
	fail    map[int]error
	// What reading a single document answers, when it differs from the inbox list.
	change    map[int]func(*Document)
	readError map[int]error
}

func (s *fakeStore) Document(_ context.Context, id int) (Document, error) {
	if err := s.readError[id]; err != nil {
		return Document{}, err
	}
	for _, d := range s.inbox {
		if d.ID == id {
			d.Tags = slices.Clone(d.Tags)
			if change := s.change[id]; change != nil {
				change(&d)
			}
			return d, nil
		}
	}
	return Document{}, ErrNotFound
}

func (s *fakeStore) Catalog(context.Context) (Catalog, error) { return s.catalog, nil }

func (s *fakeStore) Documents(_ context.Context, inbox bool) ([]Document, error) {
	if inbox {
		return s.inbox, nil
	}
	return s.filed, nil
}

func (s *fakeStore) Update(_ context.Context, id int, u Update) error {
	if err := s.fail[id]; err != nil {
		return err
	}
	s.updates[id] = u
	return nil
}

const (
	inboxTag  = 1
	autoTag   = 2
	moneyTag  = 3
	bankTag   = 4 // child of moneyTag
	manualTag = 5
)

func store() *fakeStore {
	return &fakeStore{
		catalog: Catalog{
			Correspondents: []Object{{ID: 7, Name: "Example Bank"}, {ID: 8, Name: "Acme Corp"}},
			DocumentTypes:  []Object{{ID: 9, Name: "Statement"}},
			Tags: []Tag{
				{ID: inboxTag, Name: "inbox", Inbox: true},
				{ID: autoTag, Name: "auto-filed"},
				{ID: moneyTag, Name: "money"},
				{ID: bankTag, Name: "bank", Parent: moneyTag},
				{ID: manualTag, Name: "manual"},
			},
		},
		updates: map[int]Update{},
		fail:    map[int]error{},

		change:    map[int]func(*Document){},
		readError: map[int]error{},
	}
}

func inboxDoc(id int, file, added string) Document {
	d := statement(file)
	d.ID, d.Added, d.Created = id, day(added), day(added)
	d.Title, d.Tags = "scan", []int{inboxTag, manualTag}
	return d
}

func TestRunFiles(t *testing.T) {
	s := store()
	s.inbox = []Document{
		inboxDoc(1, "STATEMENT_20260415.pdf", "2026-04-20"),
		inboxDoc(2, "other.pdf", "2026-04-20"),
		inboxDoc(3, "STATEMENT_20260231.pdf", "2026-04-20"),
	}
	r, err := Run(context.Background(), config(t, spec()), s, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Inbox != 3 || r.NotRecognised != 1 || len(r.Results) != 2 || r.Failed() {
		t.Fatalf("got %+v", r)
	}
	u, ok := s.updates[1]
	if !ok || len(s.updates) != 1 {
		t.Fatalf("updates %+v", s.updates)
	}
	// Ancestors are listed too: Paperless drops a child whose parent it removes.
	if u.Title != "Checking account 2026-04" || u.Created != day("2026-04-15") || u.Correspondent != 7 ||
		u.DocumentType != 9 || !slices.Equal(u.Tags, []int{autoTag, moneyTag, bankTag}) {
		t.Errorf("update %+v", u)
	}
	if r.Results[1].Reason != InvalidDate {
		t.Errorf("got %+v", r.Results[1])
	}
}

func TestRunMaxAge(t *testing.T) {
	s := store()
	s.inbox = []Document{
		inboxDoc(1, "STATEMENT_20260101.pdf", "2026-05-01"), // 120 days
		inboxDoc(2, "STATEMENT_20260101.pdf", "2026-05-02"), // 121
		inboxDoc(3, "STATEMENT_20260501.pdf", "2026-01-01"), // 120, in the future
		inboxDoc(4, "STATEMENT_20260502.pdf", "2026-01-01"),
	}
	r, err := Run(context.Background(), config(t, spec()), s, false)
	if err != nil {
		t.Fatal(err)
	}
	var reasons []Reason
	for _, res := range r.Results {
		reasons = append(reasons, res.Reason)
	}
	if want := []Reason{"", TooFarFromAdded, "", TooFarFromAdded}; !slices.Equal(reasons, want) {
		t.Errorf("got %q", reasons)
	}
}

func TestRunDryRunWritesNothing(t *testing.T) {
	s := store()
	s.inbox = []Document{inboxDoc(1, "STATEMENT_20260415.pdf", "2026-04-20")}
	r, err := Run(context.Background(), config(t, spec()), s, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.updates) != 0 {
		t.Fatalf("wrote %+v", s.updates)
	}
	want := []Change{
		{Field: "date", From: "2026-04-20", To: "2026-04-15"},
		{Field: "title", From: "scan", To: "Checking account 2026-04"},
		{Field: "correspondent", From: "", To: "Example Bank"},
		{Field: "type", From: "", To: "Statement"},
		{Field: "tags", From: "inbox, manual", To: "auto-filed, bank, money"},
	}
	if !slices.Equal(r.Results[0].Changes, want) {
		t.Errorf("got %+v", r.Results[0].Changes)
	}
}

func TestRunOneFailureDoesNotStopTheOthers(t *testing.T) {
	s := store()
	s.inbox = []Document{
		inboxDoc(1, "STATEMENT_20260415.pdf", "2026-04-20"),
		inboxDoc(2, "STATEMENT_20260415.pdf", "2026-04-20"),
	}
	s.fail[1] = errors.New("boom")
	r, err := Run(context.Background(), config(t, spec()), s, false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Failed() || r.Results[0].Err == nil || r.Results[1].Err != nil || len(s.updates) != 1 {
		t.Errorf("got %+v, updates %+v", r, s.updates)
	}
}

func TestUnusableNamesStopBeforeAnyWrite(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*RuleSpec, *Catalog)
		field  string
	}{
		"unknown correspondent":   {func(s *RuleSpec, _ *Catalog) { s.Correspondent = "secret" }, "correspondent"},
		"unknown type":            {func(s *RuleSpec, _ *Catalog) { s.DocumentType = "secret" }, "document_type"},
		"unknown tag":             {func(s *RuleSpec, _ *Catalog) { s.Tags = []string{"secret"} }, "tags"},
		"inbox tag":               {func(s *RuleSpec, _ *Catalog) { s.Tags = []string{"inbox"} }, "tags"},
		"child of the inbox tag":  {func(_ *RuleSpec, c *Catalog) { c.Tags[2].Parent = inboxTag }, "tags"},
		"unknown auto tag":        {func(_ *RuleSpec, c *Catalog) { c.Tags[1].Name = "x" }, "auto_tag"},
		"auto tag is an inbox":    {func(_ *RuleSpec, c *Catalog) { c.Tags[1].Inbox = true }, "auto_tag"},
		"duplicate correspondent": {func(_ *RuleSpec, c *Catalog) { c.Correspondents[1].Name = "Example Bank" }, "correspondent"},
	} {
		s, rule := store(), spec()
		tc.change(&rule, &s.catalog)
		s.inbox = []Document{inboxDoc(1, "STATEMENT_20260415.pdf", "2026-04-20")}
		cfg := config(t, rule)
		_, err := Run(context.Background(), cfg, s, false)
		var ne *NameError
		if !errors.As(err, &ne) || ne.Field != tc.field {
			t.Errorf("%s: got %v", name, err)
		}
		if len(s.updates) != 0 {
			t.Errorf("%s: wrote", name)
		}
		if _, err := Check(context.Background(), cfg, s); !errors.As(err, &ne) {
			t.Errorf("%s: check: got %v", name, err)
		}
	}
}

func TestCheck(t *testing.T) {
	filed := func(id int, file string) Document {
		d := statement(file)
		d.ID, d.Created, d.Added = id, day("2020-04-15"), day("2026-01-01")
		d.Title, d.Correspondent, d.DocumentType = "Checking account 2020-04", 7, 9
		d.Tags = []int{moneyTag, bankTag}
		return d
	}
	identical := filed(1, "STATEMENT_20200415.pdf") // old: max_age_days does not apply
	withAuto := filed(2, "STATEMENT_20200415.pdf")
	withAuto.Tags = append(withAuto.Tags, autoTag)
	different := filed(3, "STATEMENT_20200415.pdf")
	different.Title, different.Tags = "April", []int{moneyTag, bankTag, manualTag}
	refused := filed(4, "STATEMENT_20200231.pdf")
	missed := filed(5, "renamed.pdf")
	unrelated := filed(6, "renamed.pdf")
	unrelated.Correspondent = 8

	s := store()
	s.filed = []Document{identical, withAuto, different, refused, missed, unrelated}
	unused := spec()
	unused.Name, unused.Filename = "unused", `^NEVER(?P<year>)(?P<month>)(?P<day>)`
	unused.DocumentType, unused.Correspondent = "Statement", "Acme Corp"
	unused.Content = []string{"never"}

	r, err := Check(context.Background(), config(t, spec(), unused), s)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.updates) != 0 {
		t.Fatal("check wrote")
	}
	var ids []int
	for _, f := range r.Findings {
		ids = append(ids, f.ID)
	}
	if !slices.Equal(ids, []int{3, 4, 5, 6}) || !r.Differs() {
		t.Fatalf("findings %+v", r.Findings)
	}
	wantChanges := []Change{
		{Field: "title", From: "April", To: "Checking account 2020-04"},
		{Field: "tags", From: "bank, manual, money", To: "bank, money"},
	}
	if !slices.Equal(r.Findings[0].Changes, wantChanges) {
		t.Errorf("changes %+v", r.Findings[0].Changes)
	}
	if r.Findings[1].Reason != InvalidDate {
		t.Errorf("got %+v", r.Findings[1])
	}
	if !r.Findings[2].Missed || !slices.Equal(r.Findings[2].Rules, []string{"statement"}) {
		t.Errorf("got %+v", r.Findings[2])
	}
	if !r.Findings[3].Missed || !slices.Equal(r.Findings[3].Rules, []string{"unused"}) {
		t.Errorf("got %+v", r.Findings[3])
	}
	want := []RuleSummary{{Rule: "statement", Matched: 4, Identical: 2}, {Rule: "unused"}}
	if !slices.Equal(r.Summary, want) {
		t.Errorf("summary %+v", r.Summary)
	}
}

func TestRunStopsWhenTheInboxFilterIsIgnored(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		s := store()
		filed := inboxDoc(2, "STATEMENT_20260415.pdf", "2026-04-20")
		filed.Tags = []int{manualTag}
		s.inbox = []Document{inboxDoc(1, "STATEMENT_20260415.pdf", "2026-04-20"), filed}
		if _, err := Run(context.Background(), config(t, spec()), s, dryRun); err == nil {
			t.Errorf("dry run %v: no error", dryRun)
		}
		if len(s.updates) != 0 {
			t.Errorf("dry run %v: wrote %+v", dryRun, s.updates)
		}
	}
}

func TestRunLeavesAsideWhatChangedSinceTheList(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Document)
		err    error
		filed  bool
	}{
		"gone":          {err: ErrNotFound},
		"left inbox":    {change: func(d *Document) { d.Tags = []int{manualTag} }},
		"title":         {change: func(d *Document) { d.Title = "mine" }},
		"tags":          {change: func(d *Document) { d.Tags = []int{inboxTag} }},
		"date":          {change: func(d *Document) { d.Created = day("2026-04-01") }},
		"correspondent": {change: func(d *Document) { d.Correspondent = 8 }},
		"type":          {change: func(d *Document) { d.DocumentType = 9 }},
		"content":       {change: func(d *Document) { d.Content += " again" }},
		"modified":      {change: func(d *Document) { d.Modified = "later" }},
		"tag order":     {change: func(d *Document) { slices.Reverse(d.Tags) }, filed: true},
	} {
		s := store()
		s.inbox = []Document{inboxDoc(1, "STATEMENT_20260415.pdf", "2026-04-20")}
		s.change[1], s.readError[1] = tc.change, tc.err
		r, err := Run(context.Background(), config(t, spec()), s, false)
		if err != nil {
			t.Fatal(err)
		}
		want := ChangedSinceListed
		if tc.filed {
			want = ""
		}
		if r.Failed() || r.Results[0].Reason != want || (len(s.updates) == 1) != tc.filed {
			t.Errorf("%s: got %+v, updates %+v", name, r.Results, s.updates)
		}
	}
}

func TestRunRereadFailureDoesNotStopTheOthers(t *testing.T) {
	s := store()
	s.inbox = []Document{
		inboxDoc(1, "STATEMENT_20260415.pdf", "2026-04-20"),
		inboxDoc(2, "STATEMENT_20260415.pdf", "2026-04-20"),
	}
	s.readError[1] = errors.New("boom")
	r, err := Run(context.Background(), config(t, spec()), s, false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Failed() || r.Results[0].Err == nil || len(s.updates) != 1 {
		t.Errorf("got %+v, updates %+v", r.Results, s.updates)
	}
}
