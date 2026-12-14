# Paperless cross-check

![AI-assisted: Claude Code](https://img.shields.io/badge/AI--assisted-Claude%20Code-D97757) ![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)

A desktop app that compares a bank statement with the invoices and receipts in [Paperless-ngx](https://docs.paperless-ngx.com/) and lists the payments that have no matching document.

> **AI disclosure.** This project was written with the help of Claude Code, Anthropic's AI coding assistant. A person directed the work, made the design decisions and tested the app on real bank statements against a real Paperless server. The code has unit tests, but read it before you rely on it for bookkeeping.

## What it does

1. Reads a bank statement in CAMT.053, MT940, OFX/QFX or CSV format.
2. Fetches from Paperless-ngx the documents dated in the selected date range, extended by the matching window on both sides, together with the amount stored in a monetary custom field.
3. Pairs each transaction with at most one document, by amount and date, and shows the results in four tabs:

| Tab | Contents |
|---|---|
| Unmatched transactions | Transactions with no matching document. For each one: the closest document with the same amount within the tolerance (outside the date window, or already paired with another transaction), and the best document whose file name, title or OCR text contains a reference number or the counterparty name from the transaction |
| Matched | Each transaction beside its document, the days between them, and whether the reference search points to the same document |
| Documents without a payment | Documents with an amount, dated in the selected range, that no transaction was paired with. Examples: duplicates, cash payments, invoices paid from another account |
| Documents missing an amount | Documents dated in the selected range (extended by the window) where the amount field is attached but empty |

Click a column header to sort by it. Double-click a row to open its document in Paperless. In the Unmatched tab that is the closest same-amount document, or the reference match when there is none.

## Using it

1. Enter your Paperless URL and API token, click **Connect**, and choose the amount field.
2. Click **Open statement…**. The From and To dates are set to the first and last transaction dates in the file. Narrow them to check a single month, for example.
3. Click **Check**. Tick **Outgoing payments only** to leave out incoming money.
4. **Export unmatched…** saves the Unmatched tab as a semicolon-separated CSV.

## Statement formats

**Use CAMT.053, MT940 or OFX if your bank offers them.** These formats define where the date, amount, sign and currency of each transaction are, so the app reads them without guessing. How much counterparty name and description detail they carry depends on the bank.

| Format | How it is read | Notes |
|---|---|---|
| CAMT.053 (XML) | Exactly | ISO 20022 statement format, widely offered by European banks |
| MT940 | Exactly | Names and descriptions are read from the Dutch (`/NAME/`, `/REMI/`, `/CNTP/`) and German (`?20`, `?32`) layouts of the `:86:` field; other layouts give the field as plain description text |
| OFX / QFX | Exactly | Version 1 (SGML) and version 2 (XML) |
| CSV | Guessed | See below |

CSV exports differ per bank, so the app has to guess their layout. It detects:

- the encoding: UTF-8, or Windows-1252 when the file is not valid UTF-8
- the separator: semicolon, comma, tab or vertical bar
- the header row, within the first 30 lines, skipping account details above it
- which column holds what, from column names in English, Dutch, German, French and Spanish
- the date format, one per file, choosing the one under which the dates are in order
- the number style: `1.234,56` or `1,234.56`, with or without a currency sign

When it cannot tell which column holds the date or the amount, or the file has no header row, it opens a mapping screen where you assign the columns and the date order yourself. **Column mapping…** reopens that screen for the loaded CSV at any time. A mapping you make there is saved and used again for files with the same column names, or, for files without a header row, the same number of columns and separator.

Only bunq CSV exports have been tested with real data. The other formats and the CSV layouts of other banks have been tested only against sample files written for the unit tests.

## Paperless-ngx setup

The app reads each invoice's total from a custom field.

1. **Manage → Custom Fields → Create**: name it `Total` (any name works), set the data type to **Monetary**, and set a default currency.
2. **Manage → Workflows → Create**: trigger *Document Added*, with an *Assignment* action that adds the `Total` field. If your Paperless version offers it, filter the trigger on your invoice and receipt document types. New documents then arrive with an empty `Total` field.
3. For existing documents, select them in the document list and add the field with bulk edit.

Paperless does not fill in the amount by itself. Type it in, or use a separate tool such as paperless-gpt or paperless-ai to fill it from the OCR text.

Create an API token on your Paperless profile page. The app only sends read requests and never changes anything in Paperless.

## Matching rules

- A transaction and a document match when:
  - their amounts differ by no more than the tolerance (default 1 cent), comparing amounts without their sign, and
  - the document's date in Paperless is no more than the date window (default 30 days) before or after the transaction date.
- Each transaction pairs with at most one document, and each document with at most one transaction. Candidate pairs are taken in order of the smallest amount difference, then the fewest days apart.
- When both the transaction and the document state a currency, the currencies must be the same. A document amount without a currency takes the field's default currency. A transaction without a currency, as in a CSV without a currency column, can match a document in any currency.
- The reference search does not affect matching. It looks for numbers of 5 or more digits from the transaction description anywhere in the fetched documents, and for the counterparty name only in documents within the date window.

## Install

Requires Go 1.27.3 or later.

```sh
go install github.com/thinkbig1979/paperless-crosscheck@latest
```

Or from a checkout:

```sh
go build -o paperless-crosscheck .
./paperless-crosscheck                 # then use Open statement…
./paperless-crosscheck statement.xml   # or open a statement at start
```

The UI uses [gowaku](https://github.com/bankai-tensei/gowaku), which draws with the GPU and needs no cgo. On Linux it needs a Vulkan driver, X11 or Wayland, and xdg-desktop-portal for the file dialogs. gowaku also supports Windows and macOS on Apple Silicon, but this app has only been run on Linux.

## Settings and privacy

Settings are stored in `config.json` in a `paperless-crosscheck` folder in your user config directory:

| OS | Folder |
|---|---|
| Linux | `~/.config/paperless-crosscheck/` (or `$XDG_CONFIG_HOME`) |
| macOS | `~/Library/Application Support/paperless-crosscheck/` |
| Windows | `%AppData%\paperless-crosscheck\` |

The file holds the Paperless URL, the API token in plain text, the matching settings and saved CSV mappings. On Linux and macOS it is created readable by your user only (mode 0600); on Windows it gets the default permissions of your profile folder.

Statements and documents are processed in memory. The app sends nothing anywhere except read requests to your own Paperless server. Apart from its settings file, it writes files only when you export.

## Development

```sh
go test ./...
go vet ./...
```

| Path | Contents |
|---|---|
| `main.go`, `ui_*.go` | The app window |
| `internal/statement` | Statement parsers and CSV column detection |
| `internal/paperless` | Paperless-ngx API client |
| `internal/match` | Matching, closest-document hints and reference search |
| `internal/config` | Settings file |
| `scripts/third-party-notices.sh` | Regenerates `THIRD_PARTY_NOTICES.md` |

## License

[MIT](LICENSE). The dependencies use MIT, BSD and Apache 2.0 licenses, and a released binary must include their license texts: ship [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) with it. After changing dependencies, regenerate that file with `scripts/third-party-notices.sh`.
