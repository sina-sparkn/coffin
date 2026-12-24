package tui

import (
	"sort"
	"strings"
	"unicode"
)

// fuzzyScore computes a deterministic match score between query and candidate.
// Exact matches score highest, then prefixes, then word-boundary and contiguous
// subsequence matches. Returns (0, false) when query is not a subsequence.
func fuzzyScore(query, candidate string) (int, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 1, true
	}
	c := strings.ToLower(candidate)
	if c == q {
		return 10000, true
	}
	if strings.HasPrefix(c, q) {
		return 5000 + len(q)*10 - len(c), true
	}
	if idx := strings.Index(c, q); idx >= 0 {
		bonus := 0
		if idx == 0 || isWordSep(rune(c[idx-1])) {
			bonus = 200
		}
		return 2000 + bonus + len(q)*10 - idx, true
	}

	// Subsequence match with word-boundary and contiguous-run bonuses.
	qRunes := []rune(q)
	cRunes := []rune(c)
	qi := 0
	lastMatch := -2
	score := 0
	runLen := 0
	for ci, r := range cRunes {
		if qi >= len(qRunes) {
			break
		}
		if r == qRunes[qi] {
			score += 10
			if ci == 0 || isWordSep(cRunes[ci-1]) {
				score += 25
			}
			if ci == lastMatch+1 {
				runLen++
				score += 15 * runLen
			} else {
				runLen = 1
			}
			lastMatch = ci
			qi++
		}
	}
	if qi < len(qRunes) {
		return 0, false
	}
	// Slightly prefer shorter candidates.
	score -= len(cRunes) / 4
	if score < 1 {
		score = 1
	}
	return score, true
}

func isWordSep(r rune) bool {
	return r == '/' || r == '\\' || r == '-' || r == '_' || r == '.' || unicode.IsSpace(r)
}

// rankFuzzy sorts items descending by fuzzyScore against keyFn.
func rankFuzzy[T any](items []T, query string, keyFn func(T) string) []T {
	type scored struct {
		item  T
		score int
		idx   int
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return append([]T(nil), items...)
	}
	var out []scored
	hasDirect := false
	for i, it := range items {
		if s, ok := fuzzyScore(q, keyFn(it)); ok {
			if s >= 2000 {
				hasDirect = true
			}
			out = append(out, scored{item: it, score: s, idx: i})
		}
	}
	if hasDirect {
		filtered := out[:0]
		for _, s := range out {
			if s.score >= 2000 {
				filtered = append(filtered, s)
			}
		}
		out = filtered
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return out[i].idx < out[j].idx
	})
	res := make([]T, len(out))
	for i, s := range out {
		res[i] = s.item
	}
	return res
}
