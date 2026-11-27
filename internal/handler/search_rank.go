package handler

import (
	"sort"
	"strings"
	"unicode"

	"github.com/hridyesh/paperboxd-backend/internal/types"
)

// searchFillerWords are words a reader adds to describe a format rather than
// name a book, so "iron man comics" is judged on "iron" and "man".
// ponytail: fixed list; weight words by rarity if it starts misjudging queries.
var searchFillerWords = map[string]bool{
	"a": true, "an": true, "the": true, "of": true, "and": true, "by": true,
	"book": true, "books": true, "novel": true, "novels": true,
	"comic": true, "comics": true, "graphic": true, "manga": true,
	"series": true, "collection": true, "vol": true, "volume": true,
}

// queryWords returns the distinctive words of a search query, lowercased.
// A query made only of filler words keeps them all.
func queryWords(q string) []string {
	fields := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if !searchFillerWords[f] {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return fields
	}
	return out
}

// coversQuery reports whether every distinctive query word appears in the
// book's title, authors or ISBN. Fuzzy DB hits fail this ("Spider-Man Comics"
// for "iron man comics"); real matches and exact ISBNs pass.
func coversQuery(words []string, item types.BookResponse) bool {
	hay := strings.ToLower(item.VolumeInfo.Title + " " + strings.Join(item.VolumeInfo.Authors, " "))
	for _, id := range item.VolumeInfo.IndustryIdentifiers {
		hay += " " + id.Identifier
	}
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return len(words) > 0
}

// Match tiers, best first. The phrase tiers compare the whole query, filler
// words included, so "the fall" ranks The Fall above Fallen and Rainfall.
const (
	tierExact     = iota // main title is the query ("The Fall: A Novel"), or an exact ISBN
	tierPrefix           // title starts with it ("The Fall of Hyperion")
	tierPhrase           // title contains it as words ("Faking the Fall")
	tierWords            // every distinctive word, as a whole word, in title/authors/ISBN
	tierSubstring        // every distinctive word inside some word ("Fallen", "Rainfall")
	tierWeak             // fuzzy DB hit: typos, sound-alikes
)

// normalizeText lowercases and turns punctuation into single spaces, so titles
// and queries compare word by word.
func normalizeText(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// mainTitle drops a subtitle or edition note: "The Fall: A Novel" → "The Fall".
func mainTitle(t string) string {
	if i := strings.IndexAny(t, ":("); i > 0 {
		return t[:i]
	}
	return t
}

func matchTier(query string, words []string, item types.BookResponse) int {
	isbn := strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(query))
	ids := make([]string, 0, len(item.VolumeInfo.IndustryIdentifiers))
	for _, id := range item.VolumeInfo.IndustryIdentifiers {
		if id.Identifier != "" && id.Identifier == isbn {
			return tierExact
		}
		ids = append(ids, id.Identifier)
	}

	if phrase := normalizeText(query); phrase != "" {
		title := normalizeText(item.VolumeInfo.Title)
		switch {
		case normalizeText(mainTitle(item.VolumeInfo.Title)) == phrase:
			return tierExact
		case strings.HasPrefix(title+" ", phrase+" "):
			return tierPrefix
		case strings.Contains(" "+title+" ", " "+phrase+" "):
			return tierPhrase
		}
	}

	hay := " " + normalizeText(item.VolumeInfo.Title+" "+strings.Join(item.VolumeInfo.Authors, " ")+" "+strings.Join(ids, " ")) + " "
	whole := len(words) > 0
	for _, w := range words {
		if !strings.Contains(hay, " "+w+" ") {
			whole = false
			break
		}
	}
	switch {
	case whole:
		return tierWords
	case coversQuery(words, item):
		return tierSubstring
	}
	return tierWeak
}

// enoughFromDB reports whether the cache can answer alone: it already holds
// the exact title, or a full page of titles that start with the query.
// Anything less asks the external sources too, or a cache full of near
// misses ("the fall" → Fallen, Falling Sky) hides the book being named.
func enoughFromDB(query string, words []string, items []types.BookResponse, pageSize int) bool {
	prefix := 0
	for _, it := range items {
		switch matchTier(query, words, it) {
		case tierExact:
			return true
		case tierPrefix:
			prefix++
		}
	}
	return prefix >= pageSize
}

// bookKeys identifies a result across sources, so an external hit already
// cached in the DB is not listed twice.
func bookKeys(it types.BookResponse) []string {
	var keys []string
	if it.GoogleBooksID != "" {
		keys = append(keys, "g:"+it.GoogleBooksID)
	}
	for _, id := range it.VolumeInfo.IndustryIdentifiers {
		if id.Type == "ISBN_13" && id.Identifier != "" {
			keys = append(keys, "i:"+id.Identifier)
		}
	}
	return keys
}

// mergeSearchResults orders one page by match tier; within a tier, DB hits
// keep their order ahead of new external hits.
func mergeSearchResults(query string, words []string, dbItems, extItems []types.BookResponse, pageSize int) []types.BookResponse {
	seen := map[string]bool{}
	for _, it := range dbItems {
		for _, k := range bookKeys(it) {
			seen[k] = true
		}
	}
	out := append(make([]types.BookResponse, 0, len(dbItems)+len(extItems)), dbItems...)
outer:
	for _, it := range extItems {
		keys := bookKeys(it)
		for _, k := range keys {
			if seen[k] {
				continue outer
			}
		}
		for _, k := range keys {
			seen[k] = true
		}
		out = append(out, it)
	}

	type ranked struct {
		tier int
		book types.BookResponse
	}
	rs := make([]ranked, len(out))
	for i, it := range out {
		rs[i] = ranked{matchTier(query, words, it), it}
	}
	sort.SliceStable(rs, func(a, b int) bool { return rs[a].tier < rs[b].tier })

	page := make([]types.BookResponse, 0, min(len(rs), pageSize))
	for _, r := range rs[:min(len(rs), pageSize)] {
		page = append(page, r.book)
	}
	return page
}
