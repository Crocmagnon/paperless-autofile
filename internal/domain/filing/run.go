package filing

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"
)

// Change is one field of a document, before and after.
type Change struct{ Field, From, To string }

// Result is an inbox document that at least one rule matched.
type Result struct {
	ID      int
	Rules   []string
	Reason  Reason   // why it was refused, empty when it was recognised
	Err     error    // why the update failed
	Changes []Change // every field, in a dry run only
}

type RunReport struct {
	Inbox         int
	NotRecognised int
	Results       []Result
}

func (r RunReport) Failed() bool {
	return slices.ContainsFunc(r.Results, func(res Result) bool { return res.Err != nil })
}

// NotInInboxError is a document listed as part of the inbox that carries no inbox tag.
type NotInInboxError struct{ ID int }

func (e *NotInInboxError) Error() string {
	return fmt.Sprintf("document %d is listed in the inbox but has no inbox tag: nothing was written", e.ID)
}

// Run files the recognised documents of the inbox. An error means nothing was written; the
// failures on single documents are in the report.
func Run(ctx context.Context, c Config, store Store, dryRun bool) (RunReport, error) {
	res, docs, err := c.load(ctx, store, true)
	if err != nil {
		return RunReport{}, err
	}
	// A server that ignored the inbox filter would have us rewrite documents already filed.
	for _, doc := range docs {
		if !res.inInbox(doc) {
			return RunReport{}, &NotInInboxError{ID: doc.ID}
		}
	}
	report := RunReport{Inbox: len(docs)}
	for _, doc := range docs {
		o := c.Classify(doc)
		if len(o.Rules) == 0 {
			report.NotRecognised++
			continue
		}
		if o.recognised() && daysApart(o.Date, doc.Added) > c.maxAgeDays {
			o.Reason = TooFarFromAdded
		}
		result := Result{ID: doc.ID, Rules: o.Rules, Reason: o.Reason}
		if o.recognised() {
			t := res.targets[o.rule.name]
			u := Update{
				Created:       o.Date,
				Correspondent: t.correspondent,
				DocumentType:  t.documentType,
				Title:         o.Title,
				Tags:          sortedSet(append(slices.Clone(t.tags), res.auto...)),
			}
			if dryRun {
				result.Changes = res.changes(doc, u, nil)
			} else {
				result.Reason, result.Err = write(ctx, store, doc, u)
			}
		}
		report.Results = append(report.Results, result)
	}
	return report, nil
}

// write reads the document again just before updating it, so that a change made since the list
// was read is not overwritten.
func write(ctx context.Context, store Store, listed Document, u Update) (Reason, error) {
	current, err := store.Document(ctx, listed.ID)
	switch {
	case errors.Is(err, ErrNotFound):
		return ChangedSinceListed, nil
	case err != nil:
		return "", err
	case !same(listed, current):
		return ChangedSinceListed, nil
	}
	return "", store.Update(ctx, listed.ID, u)
}

// same compares every field: not every change in Paperless updates the modification time. A
// document that lost its inbox tag differs by its tags.
func same(a, b Document) bool {
	a.Tags, b.Tags = sortedSet(a.Tags), sortedSet(b.Tags)
	return reflect.DeepEqual(a, b)
}

func (c Config) load(ctx context.Context, store Store, inbox bool) (resolved, []Document, error) {
	cat, err := store.Catalog(ctx)
	if err != nil {
		return resolved{}, nil, err
	}
	res, err := c.resolve(cat)
	if err != nil {
		return resolved{}, nil, err
	}
	docs, err := store.Documents(ctx, inbox)
	return res, docs, err
}

func daysApart(a, b time.Time) int {
	d := int(a.Sub(b) / (24 * time.Hour))
	return max(d, -d)
}

// changes compares a document with an update, field by field. Tags in ignored are left out of
// the comparison.
func (r resolved) changes(doc Document, u Update, ignored []int) []Change {
	keep := func(ids []int) []int {
		return slices.DeleteFunc(sortedSet(ids), func(id int) bool { return slices.Contains(ignored, id) })
	}
	return []Change{
		{"date", doc.Created.Format(time.DateOnly), u.Created.Format(time.DateOnly)},
		{"title", doc.Title, u.Title},
		{"correspondent", nameOf(r.catalog.Correspondents, doc.Correspondent), nameOf(r.catalog.Correspondents, u.Correspondent)},
		{"type", nameOf(r.catalog.DocumentTypes, doc.DocumentType), nameOf(r.catalog.DocumentTypes, u.DocumentType)},
		{"tags", r.tagNames(keep(doc.Tags)), r.tagNames(keep(u.Tags))},
	}
}
