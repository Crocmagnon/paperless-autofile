package rulesfile

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/Crocmagnon/paperless-autofile/internal/domain/filing"
)

type sample struct {
	name, fileName, content string
	rule, title, date       string
}

var samples = map[string][]sample{
	"statement.toml": {{
		name: "statement", fileName: "STATEMENT_00012345_20260331.pdf",
		content: "Example Bank\nChecking account statement",
		rule:    "example-bank-statement", title: "Checking account 2026-03", date: "2026-03-31",
	}},
	"payslip.toml": {
		{
			name: "payslip", fileName: "scan.pdf", content: "ACME CORP\nPay slip\nPay period:  August 2026\n",
			rule: "acme-payslip", title: "Payslip Acme Corp 2026-08", date: "2026-08-31",
		},
		{
			name: "payslip with a French month without accent", fileName: "scan.pdf",
			content: "Acme Corp\nPAY PERIOD: AOUT 2026",
			rule:    "acme-payslip", title: "Payslip Acme Corp 2026-08", date: "2026-08-31",
		},
	},
	"invoice.toml": {{
		name: "energy invoice", fileName: "scan_0042.pdf",
		content: "Example Energy\nElectricity invoice\nInvoice date: 03/04/2026\n",
		rule:    "example-energy-invoice", title: "Electricity invoice 2026-03", date: "2026-04-03",
	}},
	"half-month.toml": {
		{
			name: "first half", fileName: "a.pdf",
			content: "Acme Cleaning\nInvoice\nIssued on 17/03/2026\nServices from 01/03/2026 to 15/03/2026",
			rule:    "acme-cleaning-invoice", title: "Cleaning invoice 2026-03 (01-15)", date: "2026-03-17",
		},
		{
			name: "second half", fileName: "b.pdf",
			content: "Acme Cleaning\nInvoice\nIssued on 02/04/2026\nServices from 16/03/2026 to 31/03/2026",
			rule:    "acme-cleaning-invoice", title: "Cleaning invoice 2026-03 (16-31)", date: "2026-04-02",
		},
	},
}

func TestExamples(t *testing.T) {
	// The combined file must file every sample the same way as the file it comes from.
	all := map[string][]sample{}
	for file, list := range samples {
		all[file] = list
		all["combined.toml"] = append(all["combined.toml"], list...)
	}
	files, err := filepath.Glob("../../../examples/*.toml")
	if err != nil || len(files) != len(all) {
		t.Fatalf("examples %v, %v: every file needs samples", files, err)
	}
	for _, path := range files {
		config, err := Load(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		for _, s := range all[filepath.Base(path)] {
			o := config.Classify(filing.Document{FileName: s.fileName, Content: s.content})
			if o.Reason != "" || !slices.Equal(o.Rules, []string{s.rule}) || o.Title != s.title || o.Date.Format(time.DateOnly) != s.date {
				t.Errorf("%s, %s: got %v %q %q %s", path, s.name, o.Rules, o.Reason, o.Title, o.Date.Format(time.DateOnly))
			}
		}
	}
}

var tomlBlock = regexp.MustCompile("(?s)```toml\n(.*?)```")

// The rules shown in the documentation are copied from the examples, so they are tested too.
func TestDocumentedRulesComeFromExamples(t *testing.T) {
	files, err := filepath.Glob("../../../examples/*.toml")
	if err != nil {
		t.Fatal(err)
	}
	var examples []string
	for _, path := range files {
		examples = append(examples, read(t, path))
	}
	for _, doc := range []string{"../../../README.md", "../../../docs/rules.md"} {
		rules := 0
		for _, m := range tomlBlock.FindAllStringSubmatch(read(t, doc), -1) {
			if !strings.Contains(m[1], "[[rule]]") {
				continue
			}
			rules++
			if !slices.ContainsFunc(examples, func(e string) bool { return strings.Contains(e, m[1]) }) {
				t.Errorf("%s: this block is in no example:\n%s", doc, m[1])
			}
		}
		if rules == 0 {
			t.Errorf("%s shows no rule", doc)
		}
	}
}

// The expressions shown on their own in docs/rules.md must find something in a plausible text.
func TestDocumentedExpressionsMatch(t *testing.T) {
	const text = "Example Bank\nChecking account\nExample Energy\nElectricity invoice\nContract 4521\nInvoice date: 31/03/2026\n1er avril 2026\n"
	found := 0
	for _, m := range tomlBlock.FindAllStringSubmatch(read(t, "../../../docs/rules.md"), -1) {
		if strings.Contains(m[1], "[[rule]]") || !strings.Contains(m[1], "content = [") {
			continue
		}
		var r rule
		if _, err := toml.Decode(m[1], &r); err != nil {
			t.Errorf("%s: %v", m[1], err)
			continue
		}
		for _, pattern := range r.Content {
			found++
			if !regexp.MustCompile(pattern).MatchString(text) {
				t.Errorf("%s matches nothing", pattern)
			}
		}
	}
	if found == 0 {
		t.Error("no expression found")
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
