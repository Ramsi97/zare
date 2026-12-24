// Package dedupe fingerprints post text so the same opportunity reposted in
// several channels is processed once.
//
// Exact reposts share Hash, the sha256 of the normalized text. Reposts with
// small changes (a channel's own header or footer, different emoji or links)
// are found in two steps: SimHash, a 64-bit fingerprint where similar texts
// differ in few bits, picks candidates cheaply; IsNearDuplicate then confirms
// with a strict word check. Merging two different opportunities would hide
// one from users, so the check prefers missing a duplicate to a false merge.
package dedupe

import (
	"crypto/sha256"
	"encoding/hex"
	"hash/fnv"
	"math/bits"
	"regexp"
	"strings"
	"unicode"
)

var (
	urlRe     = regexp.MustCompile(`(?i)(https?://|www\.|t\.me/)\S+`)
	mentionRe = regexp.MustCompile(`@\w+`)
)

// Normalize lowercases text and removes links, @mentions, emoji and
// punctuation, so formatting differences between channels do not matter.
// Letters in every script (including Ge'ez) and digits are kept.
func Normalize(text string) string {
	text = urlRe.ReplaceAllString(text, " ")
	text = mentionRe.ReplaceAllString(text, " ")
	var b strings.Builder
	b.Grow(len(text))
	space := true
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Fingerprint holds both fingerprints of one text.
type Fingerprint struct {
	Hash    string
	SimHash int64 // stored as BIGINT; the bits are what matter
	Words   int   // near-duplicate matching is unreliable for very short texts
}

// MinWordsForNear is the fewest distinct words a text needs before it is
// compared as a near-duplicate; short texts look alike too easily.
const MinWordsForNear = 12

// CandidateDistance is the largest number of differing SimHash bits for a
// post to be checked with IsNearDuplicate.
const CandidateDistance = 12

func Compute(text string) Fingerprint {
	norm := Normalize(text)
	sum := sha256.Sum256([]byte(norm))
	words := strings.Fields(norm)
	return Fingerprint{Hash: hex.EncodeToString(sum[:]), SimHash: int64(simhash(words)), Words: len(words)}
}

// simhash over single words. Word groups (2- or 3-grams) were measured as
// noisier on post-length texts.
func simhash(words []string) uint64 {
	var v [64]int
	add := func(s string) {
		h := fnv.New64a()
		h.Write([]byte(s)) //nolint:errcheck // never fails
		x := h.Sum64()
		for i := range 64 {
			if x&(1<<i) != 0 {
				v[i]++
			} else {
				v[i]--
			}
		}
	}
	for _, w := range words {
		add(w)
	}
	var out uint64
	for i := range 64 {
		if v[i] > 0 {
			out |= 1 << i
		}
	}
	return out
}

// Distance is the number of differing bits between two SimHashes.
func Distance(a, b int64) int { return bits.OnesCount64(uint64(a) ^ uint64(b)) }

// IsNearDuplicate reports whether one text is a repost of the other with
// only additions: every distinct word of the shorter text appears in the
// longer one, the shorter has at least MinWordsForNear distinct words, and it
// is at least 60% of the longer's size. A changed company name, role, place
// or date makes the texts differ, so they are kept apart.
func IsNearDuplicate(a, b string) bool {
	sa, sb := wordSet(a), wordSet(b)
	if len(sa) > len(sb) {
		sa, sb = sb, sa
	}
	if len(sa) < MinWordsForNear || float64(len(sa)) < 0.6*float64(len(sb)) {
		return false
	}
	for w := range sa {
		if _, ok := sb[w]; !ok {
			return false
		}
	}
	return true
}

func wordSet(text string) map[string]struct{} {
	set := map[string]struct{}{}
	for _, w := range strings.Fields(Normalize(text)) {
		set[w] = struct{}{}
	}
	return set
}
