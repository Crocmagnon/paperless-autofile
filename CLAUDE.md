# CLAUDE.md

## Privacy

This repository is public and the tool is meant for anyone. Never put a real bank, employer,
supplier, person, address or host in code, tests, examples, docs, commits or pull requests. Use
obviously fictitious names ("Example Bank", "Acme Corp", "Example Energy").

The output of `run` (without `-dry-run`) may be shipped to a third-party log service: document
ids, rule names, reasons and counts only, in errors too. Never a title, file name, document text,
correspondent, tag or regular expression.

## Commands

```sh
go test ./...
go vet ./...
golangci-lint run
nix build   # only sees git-tracked files: `git add` new files first
```

## Layout

- `cmd/paperless-autofile/`: command line, environment, output.
- `internal/domain/filing/`: rules, matching, `run`, `check`, and the interfaces they need. Never
  imports an adapter.
- `internal/adapters/paperless/`: Paperless-ngx API client.
- `internal/adapters/rulesfile/`: TOML rules file to domain configuration.
- `examples/`: rules files, each loaded and run against a sample document by a test. A `toml`
  block with `[[rule]]` in the README or `docs/rules.md` must be copied verbatim from them.
