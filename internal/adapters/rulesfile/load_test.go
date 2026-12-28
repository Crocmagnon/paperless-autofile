package rulesfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Crocmagnon/paperless-autofile/internal/domain/filing"
)

func load(t *testing.T, content string) (filing.Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

const valid = `
auto_tag = "auto-filed"

[[rule]]
name = "statement"
filename = '^(?P<year>\d{4})-(?P<month>\d\d)-(?P<day>\d\d)\.pdf$'
content = ['Example Bank']
correspondent = "Example Bank"
document_type = "Statement"
tags = ["bank"]
title = "Account {period}"
period_shift = -1
`

func TestLoad(t *testing.T) {
	c, err := load(t, valid)
	if err != nil {
		t.Fatal(err)
	}
	o := c.Classify(filing.Document{FileName: "2026-01-15.pdf", Content: "Example Bank"})
	if o.Title != "Account 2025-12" {
		t.Errorf("got %+v", o)
	}
}

func TestLoadErrors(t *testing.T) {
	for name, tc := range map[string]struct{ content, want string }{
		"unknown key":        {"auto_tag='a'\nautotag='a'", `unknown key "autotag"`},
		"unknown rule key":   {valid + "corespondent = 'Secret'", `unknown key "rule.corespondent"`},
		"misspelled table":   {"auto_tag='a'\n[[rules]]\nname='x'", `unknown key "rules"`},
		"unquoted value":     {"auto_tag = Secret", "line 1: a value is missing or not quoted"},
		"double quoted":      {"auto_tag='a'\n[[rule]]\nfilename = \"secret\\d\"", "line 3: invalid escape"},
		"twice":              {"auto_tag='a'\nauto_tag='secret'", "line 2: key defined twice"},
		"other syntax error": {"auto_tag='a'\n[[rule]", "line 2: invalid syntax"},
		"wrong type":         {"auto_tag='a'\n[[rule]]\ntags = 'secret'", `line 3: key "rule.tags": wrong type`},
		"single bracket":     {"auto_tag='a'\n[rule]\nname='secret'", "wrong type"},
		"negative age":       {"auto_tag='a'\nmax_age_days=-1", "max_age_days"},
		"no auto tag":        {"", "auto_tag is required"},
		"bad rule":           {"auto_tag='a'\n[[rule]]\nname='x'", `rule "x": missing correspondent`},
	} {
		_, err := load(t, tc.content)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) || strings.Contains(strings.ToLower(err.Error()), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Load(filepath.Join(t.TempDir(), "absent.toml")); err == nil {
		t.Error("absent file accepted")
	}
}

func TestMaxAgeDaysDefault(t *testing.T) {
	for content, want := range map[string]int{"": 120, "max_age_days = 0": 0, "max_age_days = 30": 30} {
		f, _, err := decode("auto_tag = 'a'\n" + content)
		if err != nil || f.maxAge() != want {
			t.Errorf("%q: %d %v", content, f.maxAge(), err)
		}
	}
}
