package filing

import (
	"slices"
	"strings"
)

// NameError is a name in the rules file that cannot be used. Like RuleError, it does not carry
// the name itself.
type NameError struct {
	Rule    string // empty for auto_tag
	Field   string
	Problem string
}

func (e *NameError) Error() string {
	msg := e.Field + ": " + e.Problem
	if e.Rule != "" {
		msg = "rule \"" + e.Rule + "\": " + msg
	}
	return msg
}

// target is what a rule sets, as identifiers.
type target struct {
	correspondent int
	documentType  int
	tags          []int // the rule's tags and their parents, sorted
}

type resolved struct {
	catalog Catalog
	auto    []int // the auto tag and its parents
	targets map[string]target
}

// resolve turns every name of the rules into an identifier.
func (c Config) resolve(cat Catalog) (resolved, error) {
	res := resolved{catalog: cat, targets: map[string]target{}}
	var problem string
	if res.auto, problem = tagLine(cat, c.autoTag); problem != "" {
		return res, &NameError{Field: "auto_tag", Problem: problem}
	}
	for _, r := range c.rules {
		var t target
		if t.correspondent, problem = find(cat.Correspondents, r.correspondent); problem != "" {
			return res, &NameError{Rule: r.name, Field: "correspondent", Problem: problem}
		}
		if t.documentType, problem = find(cat.DocumentTypes, r.documentType); problem != "" {
			return res, &NameError{Rule: r.name, Field: "document_type", Problem: problem}
		}
		for _, name := range r.tags {
			line, problem := tagLine(cat, name)
			if problem != "" {
				return res, &NameError{Rule: r.name, Field: "tags", Problem: problem}
			}
			t.tags = append(t.tags, line...)
		}
		t.tags = sortedSet(t.tags)
		res.targets[r.name] = t
	}
	return res, nil
}

func find(objects []Object, name string) (int, string) {
	var ids []int
	for _, o := range objects {
		if o.Name == name {
			ids = append(ids, o.ID)
		}
	}
	switch len(ids) {
	case 0:
		return 0, "no such name in Paperless"
	case 1:
		return ids[0], ""
	}
	return 0, "several objects have this name in Paperless"
}

// tagLine returns the tag and its parents. Paperless adds the parents itself, and removes a
// child along with a parent that the update leaves out, so they are always written together.
func tagLine(cat Catalog, name string) ([]int, string) {
	objects := make([]Object, len(cat.Tags))
	byID := map[int]Tag{}
	for i, t := range cat.Tags {
		objects[i] = Object{ID: t.ID, Name: t.Name}
		byID[t.ID] = t
	}
	id, problem := find(objects, name)
	if problem != "" {
		return nil, problem
	}
	var line []int
	for id != 0 && !slices.Contains(line, id) {
		if byID[id].Inbox {
			return nil, "is, or is nested under, an inbox tag"
		}
		line = append(line, id)
		id = byID[id].Parent
	}
	return line, ""
}

func sortedSet(ids []int) []int {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (r resolved) inInbox(doc Document) bool {
	return slices.ContainsFunc(r.catalog.Tags, func(t Tag) bool { return t.Inbox && slices.Contains(doc.Tags, t.ID) })
}

func nameOf(objects []Object, id int) string {
	for _, o := range objects {
		if o.ID == id {
			return o.Name
		}
	}
	return ""
}

func (r resolved) tagNames(ids []int) string {
	var names []string
	for _, t := range r.catalog.Tags {
		if slices.Contains(ids, t.ID) {
			names = append(names, t.Name)
		}
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}
