# paperless-autofile

The same documents reach your [Paperless-ngx](https://docs.paperless-ngx.com/) inbox every month:
statements, payslips, invoices. You fix the date, retype the title, pick the correspondent and
remove the inbox tag, again. The classifier guesses some of it, and you have to check every guess.

paperless-autofile files those documents for you, from rules you write once. It does the same thing
every time, sets the date too, and leaves alone what no rule clearly covers.

## One document, before and after

You upload `STATEMENT_00012345_20260331.pdf` on 3 April.

| Field         | In the inbox                   | After the next run         |
| ------------- | ------------------------------ | -------------------------- |
| Title         | `STATEMENT_00012345_20260331`  | `Checking account 2026-03` |
| Date          | 2026-04-03                     | 2026-03-31                 |
| Correspondent | (none, or a guess)             | Example Bank               |
| Document type | (none, or a guess)             | Statement                  |
| Tags          | inbox                          | bank, auto-filed           |

The rule that does it:

```toml
[[rule]]
# Your name for this rule. It appears in the logs, so keep private things out of it.
name = "example-bank-statement"

# Matched against the original file name. Single quotes keep the backslashes as they are.
#   ^ and $     start and end of the file name
#   \d+         one or more digits (the account number, which we do not need)
#   (?P<year>…) a named group: what it matches is called "year"
#   \.          a real dot
filename = '^STATEMENT_\d+_(?P<year>\d{4})(?P<month>\d{2})(?P<day>\d{2})\.pdf$'

# Also required in the text of the document. All the lines must be found.
content = ['Example Bank', 'Checking account']

# These names must already exist in Paperless, written exactly like this.
correspondent = "Example Bank"
document_type = "Statement"
tags = ["bank"]

# {period} is the year and month of the date, for example 2026-03.
title = "Checking account {period}"
```

You do not need to know TOML or regular expressions beforehand:
[docs/rules.md](docs/rules.md) starts from zero.

## What it does, and what it refuses to do

On each `run` it reads the documents in the inbox. When exactly one rule matches a document, it
writes the date, title, correspondent, document type and tags in a single request. The tags become
those of the rule plus your marker tag (`auto-filed` here): the inbox tag and any other tag the
document had are gone. Just before writing, it reads the document again, and leaves it aside if it
changed or left the inbox since the run started.

It leaves a document untouched when:

- no rule matches it, or several do;
- the captured date does not exist (31 February) or cannot be read;
- the title needs a value that was not found, or would be longer than 128 characters;
- the date is more than 120 days away from the day the document was added (configurable), which
  usually means a rule picked up the wrong date.

It never creates a correspondent, type or tag, never changes owners or permissions, never deletes a
document, and only ever writes to documents that are in the inbox. If a name in your rules does not
exist in Paperless, or if the server lists a document without an inbox tag as part of the inbox, it
stops before writing anything.

A rule is only as good as what you put in it: every document it files carries your marker tag, so
you can review them.

## Five minutes to the first filed document

You need Paperless-ngx 3.x.

**1. Install.** With Go 1.27 or later:

```sh
go install github.com/Crocmagnon/paperless-autofile/cmd/paperless-autofile@main
```

or with Nix, replacing `paperless-autofile` below with
`nix run github:Crocmagnon/paperless-autofile --`.

**2. Give it your API token.** In Paperless, open your profile (top right menu, "My Profile") and
copy the "API Auth Token" into a file named `token` that only you can read. Then, in a POSIX shell:

```sh
chmod 600 token
export PAPERLESS_URL=http://localhost:8000
export PAPERLESS_TOKEN_FILE=$PWD/token
```

The account behind the token must be able to see and change your documents, and to see your tags,
correspondents and document types.

**3. Write a first rule.** In Paperless, create the `auto-filed` tag (not an inbox tag), and the
correspondent, document type and tags your rule names. Copy
[examples/statement.toml](examples/statement.toml) to `rules.toml` and adapt it.
[docs/rules.md](docs/rules.md#write-your-first-rule) walks through it.

**4. Try it without writing anything.**

```sh
paperless-autofile run -dry-run
```

```text
document 812: rule "example-bank-statement": would be filed
  date: 2026-04-03 -> 2026-03-31
  title: STATEMENT_00012345_20260331 -> Checking account 2026-03
  correspondent: (none) -> Example Bank
  type: (none) -> Statement
  tags: inbox -> auto-filed, bank
inbox: 3 documents, 1 would be filed, 0 refused, 2 not recognised
```

**5. Prove the rule on your archive.** `check` replays your rules on the documents already out of
the inbox, and shows where they disagree. It writes nothing, and ignores both the marker tag and the
`max_age_days` limit.

```sh
paperless-autofile check
```

```text
document 640: rule "example-bank-statement": differs
  title: Statement March -> Checking account 2025-03
document 702: not matched, but has the correspondent and type of rule "example-bank-statement"
rule "example-bank-statement": 24 matched, 23 identical
310 documents outside the inbox, 2 to look at
```

Here the rule agrees with 23 of the 24 statements it matches. The other one has an old title, and
document 702 is one the rule should perhaps match and does not.

**6. File.**

```sh
paperless-autofile run
```

```text
document 812: rule "example-bank-statement": filed
inbox: 3 documents, 1 filed, 0 refused, 0 left aside, 0 failed, 2 not recognised
```

## Commands

```text
paperless-autofile run [-dry-run] [-rules rules.toml]
paperless-autofile check [-rules rules.toml]
```

| Exit code | Meaning                                                               |
| --------- | --------------------------------------------------------------------- |
| 0         | Fine. A document refused, left aside or not recognised is no error.   |
| 1         | A request to Paperless failed, or `check` found something to look at. |
| 2         | Bad rules file, names, environment, command line or inbox list. Nothing was written. |

## Run it on a timer

With systemd, put the program in `/usr/local/bin` (`sudo env GOBIN=/usr/local/bin go install …`,
or copy it), your rules and token in `/etc/paperless-autofile/`, and this in
`/etc/systemd/system/paperless-autofile.service`:

```ini
[Unit]
Description=File recurring Paperless documents

[Service]
Type=oneshot
DynamicUser=yes
# Both files can stay readable by root only: the service gets its own copies.
LoadCredential=token:/etc/paperless-autofile/token
LoadCredential=rules.toml:/etc/paperless-autofile/rules.toml
Environment=PAPERLESS_URL=http://127.0.0.1:8000
Environment=PAPERLESS_TOKEN_FILE=%d/token
ExecStart=/usr/local/bin/paperless-autofile run -rules %d/rules.toml
```

and `/etc/systemd/system/paperless-autofile.timer`:

```ini
[Unit]
Description=File recurring Paperless documents every 15 minutes

[Timer]
OnCalendar=*:0/15
Persistent=true

[Install]
WantedBy=timers.target
```

```sh
systemctl enable --now paperless-autofile.timer
journalctl -u paperless-autofile
```

## Review what was filed

In Paperless, open "Documents", filter on the tag `auto-filed`, then "Views" → "Save as...". Name it
for instance "Filed automatically" and tick "Show on dashboard" or "Show in sidebar". Sort by
"Added" to see the latest first.

Once you have checked a document you can remove the tag to keep the view short. If one is wrong,
fix it by hand: it is out of the inbox, so it will not be touched again. Then fix the rule.

## What ends up in the logs

The output of `run` holds only document ids, rule names, reasons, counts and, when a request fails,
its method, path, status or kind of network error and the names of the fields Paperless complained
about, so you can ship it to a log service. Choose rule names accordingly.

`run -dry-run` and `check` are meant for your terminal: they print titles, correspondents, types
and tags.

## License

[Unlicense](LICENSE).
