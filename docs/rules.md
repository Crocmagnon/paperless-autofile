# Writing rules

- [TOML in five minutes](#toml-in-five-minutes)
- [Write your first rule](#write-your-first-rule)
- [Regular expressions: the useful pieces](#regular-expressions-the-useful-pieces)
- [Every field](#every-field)
- [How a document is matched](#how-a-document-is-matched)
- [Recipes](#recipes)
- [Why was my document not filed?](#why-was-my-document-not-filed)

Complete files to copy are in [examples/](../examples):

| File                                             | Shows                                             |
| ------------------------------------------------ | ------------------------------------------------- |
| [statement.toml](../examples/statement.toml)     | a date taken from the file name                   |
| [payslip.toml](../examples/payslip.toml)         | a month written in words, dated at its last day   |
| [invoice.toml](../examples/invoice.toml)         | a date found only in the text, a period one month back |
| [half-month.toml](../examples/half-month.toml)   | two invoices a month, told apart in the title     |
| [combined.toml](../examples/combined.toml)       | several rules in one file                         |

## TOML in five minutes

The rules file is written in TOML. This is all of it you need.

**A setting is `key = value`**, one per line:

```toml
auto_tag = "auto-filed"
max_age_days = 120
```

Text goes between quotes. Numbers do not.

**Two kinds of quotes.** In `"double quotes"`, a backslash has a special meaning. In
`'single quotes'`, everything is taken as written. Regular expressions are full of backslashes, so
**always write them in single quotes**. Names and titles can use either; use single quotes if the
text itself contains a double quote, and double quotes if it contains an apostrophe.

```toml
filename = '^INVOICE_\d+\.pdf$'
correspondent = "Jane's Bakery"
```

**A list** goes between square brackets, with commas. It may span several lines.

```toml
tags = ["home", "energy"]
content = [
  'Example Energy',
  'Electricity invoice',
]
```

An empty list is `[]`.

**`[[rule]]` starts a new rule.** The double brackets mean "one more item in the list of rules".
Everything below belongs to that rule, up to the next `[[rule]]`. Settings for the whole file
(`auto_tag`, `max_age_days`) must therefore come **before the first `[[rule]]`**.

**`#` starts a comment**, ignored by the program.

### Common mistakes

| You wrote                              | You get                                        | Write instead                |
| -------------------------------------- | ---------------------------------------------- | ---------------------------- |
| `correspondent = Example Bank`         | `line 5: a value is missing or not quoted`     | `"Example Bank"`             |
| `filename = "scan_\d+"`                | `line 5: invalid escape in a "double quoted" string, …` | `'scan_\d+'`        |
| `tags = "bank"`                        | `line 5: key "rule.tags": wrong type of value` | `["bank"]`                   |
| `[rule]`                               | `wrong type of value`                          | `[[rule]]`                   |
| the same key twice in a rule           | `line 6: key defined twice`                    | keep one                     |
| `corespondent = "Example Bank"`        | `unknown key "rule.corespondent"`              | `correspondent`              |
| `auto_tag` below a `[[rule]]`          | `unknown key "rule.auto_tag"`                  | move it to the top           |

One mistake gives no error: in double quotes, `"\b"` is a legal TOML escape that means something
else than in single quotes. The rule simply never matches. Single quotes avoid it.

Error messages give the line number, not its content: they may end up in logs.

## Write your first rule

Take a document that comes back every month. Here is one:

```text
STATEMENT_00012345_20260331.pdf
```

**1. Find the original file name and the text.** In Paperless, open one of these documents. The
"Metadata" tab shows "Original filename". The "Content" tab shows the text that was read from the
document, which is what `content` is matched against: copy from there, not from the PDF.

**2. Describe the file name.** Start with the name itself, then replace what changes:

| Part       | Changes? | Becomes           | Meaning                        |
| ---------- | -------- | ----------------- | ------------------------------ |
| `STATEMENT_` | no     | `STATEMENT_`      | that text                      |
| `00012345` | maybe    | `\d+`             | one or more digits             |
| `_`        | no       | `_`               |                                |
| `2026`     | yes      | `(?P<year>\d{4})` | four digits, called `year`     |
| `03`       | yes      | `(?P<month>\d{2})`| two digits, called `month`     |
| `31`       | yes      | `(?P<day>\d{2})`  | two digits, called `day`       |
| `.pdf`     | no       | `\.pdf`           | a dot alone means "any character", `\.` means a dot |

Add `^` at the start and `$` at the end so that nothing else may surround it:

```toml
filename = '^STATEMENT_\d+_(?P<year>\d{4})(?P<month>\d{2})(?P<day>\d{2})\.pdf$'
```

The three groups `year`, `month` and `day` give the date of the document.

**3. Add something from the text**, so that a lookalike file from elsewhere does not match. Two
short pieces that are on every one of these documents are enough:

```toml
content = ['Example Bank', 'Checking account']
```

**4. Say what to set.** The correspondent, document type and tags must exist in Paperless, with
exactly these names (upper and lower case included). The title is yours; `{period}` becomes
`2026-03`.

**5. Put it together** in `rules.toml`:

```toml
# The tag added to every document this program files. Create it in Paperless first.
auto_tag = "auto-filed"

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

**6. Try it**, first on the inbox, then on everything you have already filed. Neither writes
anything.

```sh
paperless-autofile run -dry-run
paperless-autofile check
```

Adjust until `check` shows only differences you agree with. Then `paperless-autofile run`.

## Regular expressions: the useful pieces

A regular expression describes a piece of text. It is searched **anywhere** in the file name or the
text, unless you anchor it. The syntax is that of Go
([full reference](https://pkg.go.dev/regexp/syntax)).

| Piece           | Means                                                          |
| --------------- | -------------------------------------------------------------- |
| `abc`           | exactly that text, same case                                   |
| `(?i)`          | at the start: ignore upper and lower case                      |
| `\d`            | a digit                                                        |
| `\p{L}`         | a letter, accented or not (`\w` does not include `é` or `û`)   |
| `\s`            | a space, tab or line break                                     |
| `.`             | any character except a line break                              |
| `[/.-]`         | one of these characters                                        |
| `x+`            | one or more `x`                                                |
| `x*`            | zero or more `x`                                               |
| `x?`            | `x` or nothing                                                 |
| `\d{4}`         | exactly four digits; `\d{1,2}`: one or two                     |
| `^`, `$`        | start and end of the file name, or of the whole text           |
| `\.` `\(` `\)` `\?` `\+` `\*` `\[` `\$` | that character itself                  |
| `(?:a\|b)`      | `a` or `b`                                                     |
| `(?P<name>…)`   | a named group: what `…` matches is kept under this name        |

Two habits make rules sturdy on scanned text:

- write `\s+` rather than a space: scans often produce several, or a line break;
- keep expressions short. Match the line that carries the date, not the whole page.

## Every field

### For the whole file

| Key            | Required | Meaning                                                            |
| -------------- | -------- | ------------------------------------------------------------------ |
| `auto_tag`     | yes      | Tag added to every document filed. Must exist, must not be an inbox tag. |
| `max_age_days` | no (120) | A document whose date is more than this many days before **or after** the day it was added stays in the inbox. Exactly this many is accepted. `0` only accepts the day it was added. |

### For each `[[rule]]`

| Key             | Required | Meaning                                                           |
| --------------- | -------- | ----------------------------------------------------------------- |
| `name`          | yes      | Unique. Appears in the output and the logs.                       |
| `filename`      | one of these two | A regular expression on the original file name.           |
| `content`       | one of these two | A list of regular expressions on the text. All must match. |
| `correspondent` | yes      | Name of an existing correspondent.                                |
| `document_type` | yes      | Name of an existing document type.                                |
| `tags`          | no       | Names of existing tags, none of them an inbox tag or nested under one. Parent tags are added too. |
| `title`         | yes      | The title, with placeholders. 128 characters at most once filled in. |
| `date`          | no       | `"end_of_month"`: the date is the last day of the captured month.  |
| `period_shift`  | no (0)   | Months added to `{period}`; `-1` for the month before.            |

When both `filename` and `content` are given, both must match.

### The date

The date comes from groups named `year`, `month` and `day`, taken from `filename` or from any of
the `content` expressions:

- `year`: four digits, or two, which mean 20xx (`26` is 2026). Any other length is refused.
- `month`: a number (`3` or `03`), or its name in English or French, in full or abbreviated (`mar`,
  `sept`, `janv`, `févr`). Upper and lower case and accents do not matter, since text recognition
  often loses them: `DÉCEMBRE`, `Decembre` and `Aout` all work. Capture names with `\p{L}+`.
  One limit: a name written with decomposed accents (Unicode NFD, a plain letter followed by a
  separate accent mark, which looks identical on screen) is not recognised.
- `day`: a number. With `date = "end_of_month"` it is not needed, and ignored if present.

A rule must have these groups, or it is rejected when the file is loaded.

**A group cannot be named `period`**, since `{period}` comes from the date.

**A group name may appear only once in a rule.** Having `(?P<year>…)` both in `filename` and in a
`content` expression is an error: choose which one you trust.

For each expression, only its **first** match in the text is used.

### Placeholders in the title

| Placeholder | Becomes                                                        |
| ----------- | -------------------------------------------------------------- |
| `{period}`  | year and month of the date, `2026-03`, shifted by `period_shift` months |
| `{year}`    | year of the date, four digits                                  |
| `{month}`   | month of the date, two digits                                  |
| `{day}`     | day of the date, two digits                                    |
| `{other}`   | what the group `(?P<other>…)` matched, without surrounding spaces |

Any group name of yours works, whether it comes from `filename` or `content`. `{year}`, `{month}`
and `{day}` describe the final date, so they read `2026` and `03` even if the document says `26` and
`March`.

A placeholder name is made of letters `a` to `z`, digits and `_`. Braces are only allowed around
such a name: `{ period }`, `{contract-number}` or a forgotten `}` are errors when the file is
loaded.

`period_shift` shifts the month, not the date: one month before 31 March is February.

## How a document is matched

1. A rule matches when its `filename` and every one of its `content` expressions are found.
2. If no rule matches, the document is left alone. If two or more do, it is left alone too: make
   the rules more precise.
3. The date and title are built. An impossible date, a title group that did not take part in the
   match, or a title longer than 128 characters leaves the document alone.
4. `run` also leaves it alone if the date is further than `max_age_days` from the day it was added.
5. Just before writing, `run` reads the document again. If it was deleted, left the inbox or changed
   in the meantime, it is left aside: the next run looks at it again if it is still in the inbox.

## Recipes

Each line below goes inside a `[[rule]]`.

**A day written `1er`:**

```toml
content = ['(?P<day>\d{1,2})(?:er)?\s+(?P<month>\p{L}+)\s+(?P<year>\d{4})']
```

**A date written `31/03/2026`, `31.03.2026` or `31-03-26`:**

```toml
content = ['(?P<day>\d{2})[/.-](?P<month>\d{2})[/.-](?P<year>\d{4}|\d{2})']
```

**Anchor on a label**, so that another date on the page is not picked up:

```toml
content = ['(?i)invoice\s+date\s*:\s*(?P<day>\d{2})/(?P<month>\d{2})/(?P<year>\d{4})']
```

**Only the end of month is wanted:**

```toml
date = "end_of_month"
```

**The document bills the previous month:**

```toml
period_shift = -1
```

**Two accounts at the same bank:** write two rules that cannot both match, for instance with a
different piece of the account number in each `content`, and a different title.

**Keep a reference in the title.** Name a group as you like and use it:

```toml
content = ['Contract\s+(?P<contract>\d+)']
title = "Invoice {period}, contract {contract}"
```

## Why was my document not filed?

`run -dry-run` tells you about every document that at least one rule matches. Look for its id, the
number in its address in Paperless: 812 in `/documents/812/details`.

**It is listed as `refused`:**

| Reason                                          | What to look at                                  |
| ----------------------------------------------- | ------------------------------------------------ |
| `several rules match`                           | The line names them. Make one of them stricter.  |
| `no valid date in the captured groups`          | A group captured the wrong thing, or an optional group captured nothing. |
| `the title uses a group that did not match`     | The group is optional, or captured only spaces.  |
| `the title is longer than 128 characters`       | A group captured too much, often with `.*`.      |
| `date too far from the date added`              | Usually the wrong date of the page was captured. For an old document you upload now, file it by hand or raise `max_age_days` for one run. |

**It is not listed:** no rule matched it.

- Is it in the inbox? `run` only looks there.
- Compare `filename` with "Original filename" in the "Metadata" tab. Is the extension `.PDF`
  rather than `.pdf`? Add `(?i)`.
- Compare each `content` expression with the "Content" tab, not with the PDF. Text recognition may
  have read `1` for `l`, dropped an accent or split a word.
- Remove the `content` lines, run again, and put them back one at a time: the one that makes the
  document disappear is the culprit.
- A special character such as `(` or `.` needs a backslash to mean itself.

**It says `left aside`:** someone, or something, changed the document between the moment `run` listed
the inbox and the moment it was about to write. Nothing was written and there is nothing to fix.

**It says `failed`:** reading or changing the document did not work. When Paperless answered, the
line gives the status and the names of the fields it complained about; 403 means the account may not
change this document. Otherwise it gives one of `timed out`, `connection refused`, `host not found`,
`cancelled`, `network or protocol error` or `invalid response`.

**The program stops before doing anything:** for a problem in the rules, the message names the rule
and the field. A name that does not exist in Paperless, or exists twice, has to be fixed first.

`document 812 is listed in the inbox but has no inbox tag` means the server did not filter the list as
asked, or the account cannot see one of your inbox tags.
