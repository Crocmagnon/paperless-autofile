package filing

import (
	"context"
	"slices"
)

// Finding is a filed document on which the rules disagree with what is in Paperless.
type Finding struct {
	ID      int
	Rules   []string
	Reason  Reason
	Missed  bool // no rule matched, but Rules would give it this correspondent and type
	Changes []Change
}

type RuleSummary struct {
	Rule      string
	Matched   int // documents this rule alone matched, refused ones included
	Identical int
}

type CheckReport struct {
	Documents int
	Findings  []Finding
	Summary   []RuleSummary
}

func (r CheckReport) Differs() bool { return len(r.Findings) > 0 }

// Check replays the rules on the documents outside the inbox. It writes nothing and ignores
// max_age_days.
func Check(ctx context.Context, c Config, store Store) (CheckReport, error) {
	res, docs, err := c.load(ctx, store, false)
	if err != nil {
		return CheckReport{}, err
	}
	report := CheckReport{Documents: len(docs), Summary: make([]RuleSummary, len(c.rules))}
	index := map[string]int{}
	for i, r := range c.rules {
		report.Summary[i].Rule = r.name
		index[r.name] = i
	}
	for _, doc := range docs {
		o := c.Classify(doc)
		f := Finding{ID: doc.ID, Rules: o.Rules, Reason: o.Reason}
		switch {
		case len(o.Rules) == 0:
			for _, r := range c.rules {
				t := res.targets[r.name]
				if t.correspondent == doc.Correspondent && t.documentType == doc.DocumentType {
					f.Missed = true
					f.Rules = append(f.Rules, r.name)
				}
			}
			if !f.Missed {
				continue
			}
		case o.recognised():
			summary := &report.Summary[index[o.rule.name]]
			summary.Matched++
			t := res.targets[o.rule.name]
			u := Update{o.Date, t.correspondent, t.documentType, o.Title, t.tags}
			// The auto tag says who filed the document, not whether it is filed right.
			ignored := slices.DeleteFunc(slices.Clone(res.auto), func(id int) bool { return slices.Contains(t.tags, id) })
			f.Changes = slices.DeleteFunc(res.changes(doc, u, ignored), func(ch Change) bool { return ch.From == ch.To })
			if len(f.Changes) == 0 {
				summary.Identical++
				continue
			}
		case o.Reason != Ambiguous:
			report.Summary[index[o.rule.name]].Matched++
		}
		report.Findings = append(report.Findings, f)
	}
	return report, nil
}
