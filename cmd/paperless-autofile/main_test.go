package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rules = `
auto_tag = "auto-filed"

[[rule]]
name = "statement"
filename = '^STATEMENT_(?P<year>\d{4})(?P<month>\d\d)(?P<day>\d\d)'
correspondent = "Example Bank"
document_type = "Statement"
title = "Account {period}"
`

const token = "s3cr3t-token"

type fakePaperless struct {
	inbox, filed []string
	patchStatus  map[string]int
	patched      []string
	gone         map[string]bool
}

func document(id int, file, title string) string {
	return fmt.Sprintf(`{"id":%d,"title":%q,"content":"PRIVATE TEXT","original_file_name":%q,"created":"2026-04-20",`+
		`"added":"2026-04-20T10:00:00Z","correspondent":3,"document_type":4,"tags":[1]}`, id, title, file)
}

func (p *fakePaperless) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(results ...string) {
		_, _ = fmt.Fprintf(w, `{"next":null,"results":[%s]}`, strings.Join(results, ","))
	}
	switch {
	case r.Method == http.MethodPatch:
		if status := p.patchStatus[r.URL.Path]; status != 0 {
			w.WriteHeader(status)
			_, _ = fmt.Fprintf(w, `{"title":["PRIVATE %s"]}`, token)
			return
		}
		body, _ := io.ReadAll(r.Body)
		p.patched = append(p.patched, r.URL.Path+" "+string(body))
		_, _ = fmt.Fprintf(w, `{"id":%s}`, strings.Split(r.URL.Path, "/")[3])
	case strings.HasPrefix(r.URL.Path, "/api/documents/") && r.URL.Path != "/api/documents/":
		for _, d := range p.inbox {
			if !p.gone[r.URL.Path] && strings.HasPrefix(d, `{"id":`+strings.Split(r.URL.Path, "/")[3]+`,`) {
				_, _ = fmt.Fprint(w, d)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	case r.URL.Path == "/api/correspondents/":
		reply(`{"id":3,"name":"Example Bank"}`)
	case r.URL.Path == "/api/document_types/":
		reply(`{"id":4,"name":"Statement"}`)
	case r.URL.Path == "/api/tags/":
		reply(`{"id":1,"name":"inbox","is_inbox_tag":true}`, `{"id":2,"name":"auto-filed"}`)
	case r.URL.Query().Get("is_in_inbox") == "true":
		reply(p.inbox...)
	default:
		reply(p.filed...)
	}
}

// execute runs the program against p and returns its exit code and output.
func execute(t *testing.T, p *fakePaperless, rulesContent string, args ...string) (int, string, string) {
	t.Helper()
	server := httptest.NewServer(p)
	t.Cleanup(server.Close)
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	env := map[string]string{"PAPERLESS_URL": server.URL, "PAPERLESS_TOKEN_FILE": write("token", " "+token+"\n")}
	if len(args) > 0 {
		args = append([]string{args[0], "-rules", write("rules.toml", rulesContent)}, args[1:]...)
	}
	var stdout, stderr strings.Builder
	code := run(context.Background(), args, func(k string) string { return env[k] }, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func inbox() *fakePaperless {
	return &fakePaperless{inbox: []string{
		document(10, "STATEMENT_20260415_PRIVATE.pdf", "PRIVATE TITLE"),
		document(11, "PRIVATE.pdf", "PRIVATE TITLE"),
		document(12, "STATEMENT_20260231.pdf", "PRIVATE TITLE"),
		document(13, "STATEMENT_20260416.pdf", "PRIVATE TITLE"),
	}}
}

func TestRunLogsOnlyIDsRulesReasonsAndCounts(t *testing.T) {
	p := inbox()
	p.patchStatus = map[string]int{"/api/documents/10/": 400}
	code, stdout, stderr := execute(t, p, rules, "run")
	want := `document 10: rule "statement": failed: PATCH /api/documents/10/: status 400 (keys: title)
document 12: rule "statement": refused: no valid date in the captured groups
document 13: rule "statement": filed
inbox: 4 documents, 1 filed, 1 refused, 0 left aside, 1 failed, 1 not recognised
`
	if code != 1 || stdout != want || stderr != "" {
		t.Errorf("code %d\n%s%s", code, stdout, stderr)
	}
	if len(p.patched) != 1 || !strings.HasPrefix(p.patched[0], "/api/documents/13/ ") {
		t.Errorf("patched %q", p.patched)
	}
}

func TestDryRun(t *testing.T) {
	p := inbox()
	p.inbox = p.inbox[3:]
	code, stdout, stderr := execute(t, p, rules, "run", "-dry-run")
	want := `document 13: rule "statement": would be filed
  date: 2026-04-20 -> 2026-04-16
  title: PRIVATE TITLE -> Account 2026-04
  correspondent: Example Bank -> Example Bank
  type: Statement -> Statement
  tags: inbox -> auto-filed
inbox: 1 documents, 1 would be filed, 0 refused, 0 not recognised
`
	if code != 0 || stdout != want || stderr != "" || len(p.patched) != 0 {
		t.Errorf("code %d\n%s%s", code, stdout, stderr)
	}
}

func TestCheck(t *testing.T) {
	filed := func(id int, file, title string) string {
		return strings.Replace(document(id, file, title), `"tags":[1]`, `"tags":[]`, 1)
	}
	p := &fakePaperless{filed: []string{filed(20, "STATEMENT_20260420.pdf", "Account 2026-04")}}
	code, stdout, _ := execute(t, p, rules, "check")
	want := `rule "statement": 1 matched, 1 identical
1 documents outside the inbox, 0 to look at
`
	if code != 0 || stdout != want {
		t.Errorf("code %d\n%s", code, stdout)
	}

	p.filed = append(p.filed, filed(21, "STATEMENT_20260420.pdf", "April"),
		filed(22, "STATEMENT_20260231.pdf", "x"), filed(23, "other.pdf", "x"))
	code, stdout, _ = execute(t, p, rules, "check")
	want = `document 21: rule "statement": differs
  title: April -> Account 2026-04
document 22: rule "statement": refused: no valid date in the captured groups
document 23: not matched, but has the correspondent and type of rule "statement"
rule "statement": 3 matched, 1 identical
4 documents outside the inbox, 3 to look at
`
	if code != 1 || stdout != want || len(p.patched) != 0 {
		t.Errorf("code %d\n%s", code, stdout)
	}
}

func TestBadConfigurationExits2(t *testing.T) {
	for name, tc := range map[string]struct {
		rules string
		args  []string
	}{
		"no command":      {rules, nil},
		"unknown command": {rules, []string{"file"}},
		"unknown flag":    {rules, []string{"run", "-force"}},
		"extra argument":  {rules, []string{"check", "now"}},
		"dry run check":   {rules, []string{"check", "-dry-run"}},
		"bad rules":       {"auto_tag = ''", []string{"run"}},
		"unknown name":    {strings.Replace(rules, `"Example Bank"`, `"PRIVATE"`, 1), []string{"run"}},
	} {
		p := inbox()
		code, _, stderr := execute(t, p, tc.rules, tc.args...)
		if code != 2 || len(p.patched) != 0 || stderr == "" || strings.Contains(stderr, "PRIVATE") {
			t.Errorf("%s: code %d, %s", name, code, stderr)
		}
	}
}

func TestEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.toml")
	if err := os.WriteFile(path, []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, env := range map[string]map[string]string{
		"nothing":    {},
		"no token":   {"PAPERLESS_URL": "http://127.0.0.1:1"},
		"no file":    {"PAPERLESS_URL": "http://127.0.0.1:1", "PAPERLESS_TOKEN_FILE": empty + "-absent"},
		"empty file": {"PAPERLESS_URL": "http://127.0.0.1:1", "PAPERLESS_TOKEN_FILE": empty},
		"bad url":    {"PAPERLESS_URL": "paperless", "PAPERLESS_TOKEN_FILE": path},
	} {
		var stderr strings.Builder
		code := run(context.Background(), []string{"run", "-rules", path}, func(k string) string { return env[k] }, io.Discard, &stderr)
		if code != 2 || stderr.Len() == 0 {
			t.Errorf("%s: code %d, %s", name, code, &stderr)
		}
	}
}

func TestIgnoredInboxFilterExits2(t *testing.T) {
	for _, args := range [][]string{{"run"}, {"run", "-dry-run"}} {
		p := inbox()
		p.inbox = append(p.inbox, strings.Replace(document(14, "other.pdf", "x"), `"tags":[1]`, `"tags":[2]`, 1))
		code, stdout, stderr := execute(t, p, rules, args...)
		if code != 2 || stdout != "" || len(p.patched) != 0 || !strings.Contains(stderr, "document 14") {
			t.Errorf("%v: code %d\n%s%s", args, code, stdout, stderr)
		}
	}
}

func TestRunLeavesAsideADeletedDocument(t *testing.T) {
	p := inbox()
	p.inbox = p.inbox[3:]
	p.gone = map[string]bool{"/api/documents/13/": true}
	code, stdout, stderr := execute(t, p, rules, "run")
	want := `document 13: rule "statement": left aside: changed or left the inbox during the run
inbox: 1 documents, 0 filed, 0 refused, 1 left aside, 0 failed, 0 not recognised
`
	if code != 0 || stdout != want || stderr != "" || len(p.patched) != 0 {
		t.Errorf("code %d\n%s%s", code, stdout, stderr)
	}
}
