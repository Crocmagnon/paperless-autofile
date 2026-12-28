// Package rulesfile reads the TOML rules file.
package rulesfile

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/Crocmagnon/paperless-autofile/internal/domain/filing"
)

const defaultMaxAgeDays = 120

type file struct {
	AutoTag    string `toml:"auto_tag"`
	MaxAgeDays *int   `toml:"max_age_days"`
	Rules      []rule `toml:"rule"`
}

type rule struct {
	Name          string   `toml:"name"`
	Filename      string   `toml:"filename"`
	Content       []string `toml:"content"`
	Correspondent string   `toml:"correspondent"`
	DocumentType  string   `toml:"document_type"`
	Tags          []string `toml:"tags"`
	Title         string   `toml:"title"`
	Date          string   `toml:"date"`
	PeriodShift   int      `toml:"period_shift"`
}

func (f file) maxAge() int {
	if f.MaxAgeDays == nil {
		return defaultMaxAgeDays
	}
	return *f.MaxAgeDays
}

// Load reads and validates a rules file. Its errors quote no value from the file: they may be
// shipped to third parties.
func Load(path string) (filing.Config, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return filing.Config{}, fmt.Errorf("rules file: %w", err)
	}
	f, meta, err := decode(string(content))
	if err != nil {
		return filing.Config{}, fmt.Errorf("rules file: %w", err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return filing.Config{}, fmt.Errorf("rules file: unknown key %q", unknown[0].String())
	}
	specs := make([]filing.RuleSpec, len(f.Rules))
	for i, r := range f.Rules {
		specs[i] = filing.RuleSpec(r)
	}
	c, err := filing.NewConfig(f.AutoTag, f.maxAge(), specs)
	if err != nil {
		return filing.Config{}, fmt.Errorf("rules file: %w", err)
	}
	return c, nil
}

func decode(content string) (file, toml.MetaData, error) {
	var f file
	meta, err := toml.Decode(content, &f)
	if err != nil {
		err = sanitize(err)
	}
	return f, meta, err
}

var position = regexp.MustCompile(`^toml: line (\d+) \(last key "([^"]*)"\)`)

// sanitize rewrites a TOML error: the library quotes what it could not read.
func sanitize(err error) error {
	var parse toml.ParseError
	if errors.As(err, &parse) {
		problem := "invalid syntax"
		switch {
		case strings.HasPrefix(parse.Message, "expected value"):
			problem = "a value is missing or not quoted"
		case strings.HasPrefix(parse.Message, "invalid escape"):
			problem = `invalid escape in a "double quoted" string, write regular expressions in 'single quotes'`
		case strings.Contains(parse.Message, "already been defined"):
			problem = "key defined twice"
		}
		return fmt.Errorf("line %d: %s", parse.Position.Line, problem)
	}
	m := position.FindStringSubmatch(err.Error())
	if m == nil {
		return errors.New("invalid TOML")
	}
	known := []string{
		"auto_tag", "max_age_days", "rule", "rule.name", "rule.filename", "rule.content", "rule.correspondent",
		"rule.document_type", "rule.tags", "rule.title", "rule.date", "rule.period_shift",
	}
	if !slices.Contains(known, m[2]) {
		return fmt.Errorf("line %s: wrong type of value", m[1])
	}
	return fmt.Errorf("line %s: key %q: wrong type of value", m[1], m[2])
}
