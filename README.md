# Paperless cross-check

![AI-assisted: Claude Code](https://img.shields.io/badge/AI--assisted-Claude%20Code-D97757) ![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)

A desktop app that compares a bank statement with the invoices and receipts in [Paperless-ngx](https://docs.paperless-ngx.com/) and lists the payments that have no document.

> **AI disclosure.** This project was written with the help of Claude Code, Anthropic's AI coding assistant. A person directed the work, made the design decisions and tested the app on real statements and a real Paperless server. The code has unit tests, but read it before you rely on it for bookkeeping.

## What it does

1. Reads a bank statement: CAMT.053, MT940, OFX/QFX or CSV.
2. Fetches the documents in the same period from Paperless-ngx, with the amount you keep in a monetary custom field.
3. Pairs each transaction with one document by amount and date, and shows the results in four tabs:

| Tab | Contents |
|---|---|
| Unmatched transactions | Payments with no document, with the closest same-amount document and any document that mentions the payment's reference or counterparty |
| Matched | Each payment beside its document, the date gap and whether a reference in the document confirms the pair |
| Documents without a payment | Documents with an amount in the period that no transaction claimed, such as duplicates, cash payments or invoices paid from another account |
| Documents missing an amount | Documents where the amount field is attached but empty |

Every column sorts, and a double click opens the document in Paperless.

## Statement formats

**Use CAMT.053, MT940 or OFX if your bank offers them.** These formats state the date, amount, sign and currency of every transaction, so the app reads them exactly.

| Format | Read | Notes |
|---|---|---|
| CAMT.053 (XML) | Exactly | ISO 20022; EU banks offer it for SEPA accounts |
| MT940 | Exactly | Dutch (`/NAME/`, `/REMI/`) and German (`?20`, `?32`) layouts of the `:86:` field |
| OFX / QFX | Exactly | Versions 1 (SGML) and 2 (XML) |
| CSV | Guessed | See below |

CSV exports differ per bank, so the app has to guess. It works out the encoding (UTF-8 or Windows-1252), the separator, the header row (skipping lines above it), the columns (from names in English, Dutch, German, French and Spanish), the date order and the number style (`1.234,56` or `1,234.56`). When it is not sure, it opens a mapping screen where you assign the columns yourself. The mapping is saved and reused for later exports with the same header.

Only bunq CSV exports have been tested with real data. The other formats and bank layouts are tested against sample files written from their published specifications.

## Paperless-ngx setup

The app needs each invoice's total in a custom field.

1. **Manage → Custom Fields → Create**: name it `Total` (any name works), data type **Monetary**, and set a default currency.
2. **Manage → Workflows → Create**: trigger *Document Added*, optionally filtered on your invoice and receipt document types, with an *Assignment* action that adds the `Total` field. New documents then arrive with an empty `Total` to fill in.
3. For existing documents, select them in the document list and add the field with bulk edit.

Paperless does not read the amount from the document by itself. You can type it in, or use a tool such as paperless-gpt or paperless-ai to fill it from the OCR text.

Create an API token on your Paperless profile page. The app only reads from Paperless and never changes documents.

## Matching rules

- A transaction and a document match when their amounts are equal within the tolerance (default 1 cent; signs are ignored) and the document date is within the window of the payment date (default 30 days).
- Each document pairs with at most one transaction. Closest pairs are taken first.
- Currencies must agree when both sides state one. A document value without a currency takes the field's default currency.
- References found in a document's file name, title or OCR text are shown as evidence only. They do not change the matching.

## Install

Requires Go 1.27.3 or later.

```sh
go install github.com/thinkbig1979/paperless-crosscheck@latest
```

Or from a checkout:

```sh
go build -o paperless-crosscheck .
./paperless-crosscheck                 # open a statement from the app
./paperless-crosscheck statement.xml   # or pass one on the command line
```

The UI uses [gowaku](https://github.com/bankai-tensei/gowaku), which draws with the GPU and needs no cgo. On Linux it needs a Vulkan driver, X11 or Wayland, and xdg-desktop-portal for the file dialogs. It also runs on Windows and on macOS (Apple Silicon only).

## Settings and privacy

Settings, including the Paperless URL, API token and saved CSV mappings, are stored in `~/.config/paperless-crosscheck/config.json` (or your platform's config directory). The file is readable by your user only. Statements and documents are processed in memory and nothing is sent anywhere except the read requests to your own Paperless server.

## Development

```sh
go test ./...
go vet ./...
```

| Package | Contents |
|---|---|
| `internal/statement` | Statement parsers and CSV column detection |
| `internal/paperless` | Paperless-ngx API client |
| `internal/match` | Matching, closest-document hints and reference evidence |
| `internal/config` | Settings file |

## License

[MIT](LICENSE). The dependencies use MIT, BSD and Apache 2.0 licenses; a released binary must include their license texts.
