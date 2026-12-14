package match

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/thinkbig1979/paperless-crosscheck/internal/paperless"
	"github.com/thinkbig1979/paperless-crosscheck/internal/statement"
)

// Hit is a document that mentions a reference or the name of a transaction.
// It is evidence for the user to judge, not a match.
type Hit struct {
	Doc   paperless.Document
	What  string // the reference or name token found
	Where string // "file name", "title" or "OCR text"
}

var digitRun = regexp.MustCompile(`\d+`)

// References returns the runs of 5 or more digits in a bank description,
// such as invoice numbers and payment references, without duplicates.
func References(desc string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range digitRun.FindAllString(desc, -1) {
		if len(r) >= 5 && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

// nameStopwords are parts of company names that say nothing about who it is.
var nameStopwords = map[string]bool{
	"group": true, "holding": true, "holdings": true, "hold": true, "only": true,
	"gmbh": true, "limited": true, "corp": true, "company": true, "services": true,
	"nederland": true, "international": true, "europe": true, "payments": true,
}

// NameTokens returns the words of a counterparty name worth looking for:
// lower case, 4 characters or more, legal forms and filler left out.
func NameTokens(name string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len([]rune(w)) >= 4 && !nameStopwords[w] && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

func isWordRune(r byte) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0x80
}

// containsBounded reports whether s holds sub with no character of the
// class edge (letters and digits for words, digits for numbers) on either side.
func containsBounded(s, sub string, edge func(byte) bool) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], sub)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(sub)
		if (start == 0 || !edge(s[start-1])) && (end == len(s) || !edge(s[end])) {
			return true
		}
		i = start + 1
	}
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// joinDigitGroups removes a space, dot or hyphen between two digits, so that
// a reference printed as 1234 5678 9012 3456 reads as 1234567890123456.
func joinDigitGroups(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c == ' ' || c == '.' || c == '-') && i > 0 && i+1 < len(s) && isDigit(s[i-1]) && isDigit(s[i+1]) {
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// Evidence looks for the document that best supports transaction t: one
// whose file name, title or OCR text holds a reference from its description
// (any date), or failing that a word of its counterparty name (within
// windowDays). Among equals the closest date wins.
func Evidence(t statement.Transaction, docs []paperless.Document, windowDays int) (Hit, bool) {
	refs := References(t.Description)
	names := NameTokens(t.Name)
	if len(refs) == 0 && len(names) == 0 {
		return Hit{}, false
	}
	var best Hit
	bestRank, bestGap := 0, 0 // rank 2 = reference, 1 = name
	for _, d := range docs {
		gap := days(t.Date, d.Created)
		for _, src := range []struct{ where, text string }{
			{"file name", d.FileName}, {"title", d.Title}, {"OCR text", d.Content},
		} {
			if src.text == "" {
				continue
			}
			text := strings.ToLower(src.text)
			rank, what := 0, ""
			joined := ""
			for _, r := range refs {
				if containsBounded(text, r, isDigit) {
					rank, what = 2, r
					break
				}
				if joined == "" {
					joined = joinDigitGroups(text)
				}
				if containsBounded(joined, r, isDigit) {
					rank, what = 2, r
					break
				}
			}
			if rank == 0 && gap <= windowDays {
				for _, n := range names {
					if containsBounded(text, n, isWordRune) {
						rank, what = 1, n
						break
					}
				}
			}
			if rank == 0 {
				continue
			}
			if rank > bestRank || (rank == bestRank && gap < bestGap) {
				best, bestRank, bestGap = Hit{Doc: d, What: what, Where: src.where}, rank, gap
			}
		}
	}
	return best, bestRank > 0
}
