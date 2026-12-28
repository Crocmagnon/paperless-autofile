// Command paperless-autofile files recurring Paperless-ngx documents by explicit rules.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Crocmagnon/paperless-autofile/internal/adapters/paperless"
	"github.com/Crocmagnon/paperless-autofile/internal/adapters/rulesfile"
	"github.com/Crocmagnon/paperless-autofile/internal/domain/filing"
)

const (
	exitOK = 0
	// A request failed, or check found differences.
	exitFailed = 1
	// Bad configuration or usage.
	exitUsage = 2
)

const usage = `usage:
  paperless-autofile run [-dry-run] [-rules rules.toml]
  paperless-autofile check [-rules rules.toml]

environment:
  PAPERLESS_URL         address of the Paperless-ngx server
  PAPERLESS_TOKEN_FILE  file holding the API token`

func main() {
	// net/http logs some malformed answers itself, quoting what the server sent.
	log.SetOutput(io.Discard)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fail := func(code int, message any) int {
		_, _ = fmt.Fprintln(stderr, "paperless-autofile:", message)
		return code
	}
	if len(args) == 0 || (args[0] != "run" && args[0] != "check") {
		_, _ = fmt.Fprintln(stderr, usage)
		return exitUsage
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	rulesPath := flags.String("rules", "rules.toml", "rules file")
	var dryRun bool
	if command == "run" {
		flags.BoolVar(&dryRun, "dry-run", false, "print what would change, write nothing")
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if flags.NArg() > 0 {
		return fail(exitUsage, "unexpected argument")
	}

	config, err := rulesfile.Load(*rulesPath)
	if err != nil {
		return fail(exitUsage, err)
	}
	client, err := newClient(getenv)
	if err != nil {
		return fail(exitUsage, err)
	}

	var code int
	if command == "run" {
		var report filing.RunReport
		if report, err = filing.Run(ctx, config, client, dryRun); err == nil {
			code = printRun(stdout, report, dryRun)
		}
	} else {
		var report filing.CheckReport
		if report, err = filing.Check(ctx, config, client); err == nil {
			code = printCheck(stdout, report)
		}
	}
	var name *filing.NameError
	var notInInbox *filing.NotInInboxError
	switch {
	case errors.As(err, &name), errors.As(err, &notInInbox):
		return fail(exitUsage, err)
	case err != nil:
		return fail(exitFailed, err)
	}
	return code
}

// newClient reads the token from a file so that it shows up neither in the arguments nor in the
// environment of the process.
func newClient(getenv func(string) string) (*paperless.Client, error) {
	url, tokenFile := getenv("PAPERLESS_URL"), getenv("PAPERLESS_TOKEN_FILE")
	if url == "" || tokenFile == "" {
		return nil, errors.New("PAPERLESS_URL and PAPERLESS_TOKEN_FILE must be set")
	}
	content, err := os.ReadFile(tokenFile)
	if err != nil {
		return nil, fmt.Errorf("PAPERLESS_TOKEN_FILE: %w", err)
	}
	token := strings.TrimSpace(string(content))
	if token == "" {
		return nil, errors.New("PAPERLESS_TOKEN_FILE: the file is empty")
	}
	client, err := paperless.New(url, token, &http.Client{Timeout: time.Minute})
	if err != nil {
		return nil, fmt.Errorf("PAPERLESS_URL: %w", err)
	}
	return client, nil
}
