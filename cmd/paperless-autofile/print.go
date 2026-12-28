package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/Crocmagnon/paperless-autofile/internal/domain/filing"
)

// printRun prints, outside a dry run, nothing but document ids, rule names, reasons and counts:
// these lines may be shipped to third parties.
func printRun(w io.Writer, r filing.RunReport, dryRun bool) int {
	printf := printer(w)
	verb := "filed"
	if dryRun {
		verb = "would be filed"
	}
	var filed, refused, leftAside, failed int
	for _, res := range r.Results {
		outcome := verb
		switch {
		case res.Reason == filing.ChangedSinceListed:
			leftAside++
			outcome = "left aside: " + string(res.Reason)
		case res.Reason != "":
			refused++
			outcome = "refused: " + string(res.Reason)
		case res.Err != nil:
			failed++
			outcome = "failed: " + res.Err.Error()
		default:
			filed++
		}
		printf("document %d: %s: %s\n", res.ID, ruleNames(res.Rules), outcome)
		for _, c := range res.Changes {
			printChange(printf, c)
		}
	}
	writing := "" // what can only happen when writing
	if !dryRun {
		writing = fmt.Sprintf(" %d left aside, %d failed,", leftAside, failed)
	}
	printf("inbox: %d documents, %d %s, %d refused,%s %d not recognised\n",
		r.Inbox, filed, verb, refused, writing, r.NotRecognised)
	if r.Failed() {
		return exitFailed
	}
	return exitOK
}

func printCheck(w io.Writer, r filing.CheckReport) int {
	printf := printer(w)
	for _, f := range r.Findings {
		switch {
		case f.Missed:
			printf("document %d: not matched, but has the correspondent and type of %s\n", f.ID, ruleNames(f.Rules))
		case f.Reason != "":
			printf("document %d: %s: refused: %s\n", f.ID, ruleNames(f.Rules), f.Reason)
		default:
			printf("document %d: %s: differs\n", f.ID, ruleNames(f.Rules))
			for _, c := range f.Changes {
				printChange(printf, c)
			}
		}
	}
	for _, s := range r.Summary {
		printf("rule %q: %d matched, %d identical\n", s.Rule, s.Matched, s.Identical)
	}
	printf("%d documents outside the inbox, %d to look at\n", r.Documents, len(r.Findings))
	if r.Differs() {
		return exitFailed
	}
	return exitOK
}

// printer ignores write errors: there is nowhere left to report them.
func printer(w io.Writer) func(string, ...any) {
	return func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }
}

func printChange(printf func(string, ...any), c filing.Change) {
	value := func(s string) string {
		if s == "" {
			return "(none)"
		}
		return s
	}
	printf("  %s: %s -> %s\n", c.Field, value(c.From), value(c.To))
}

func ruleNames(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = fmt.Sprintf("%q", n)
	}
	noun := "rule "
	if len(names) > 1 {
		noun = "rules "
	}
	return noun + strings.Join(quoted, ", ")
}
