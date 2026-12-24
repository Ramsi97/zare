package classify

import (
	"context"
	"regexp"
	"strings"
)

// keyword is a pattern and its weight toward one type. English uses word
// boundaries; Amharic (Ge'ez script) has no ASCII word boundary, so it uses
// substring matching.
type keyword struct {
	re     *regexp.Regexp // nil for substring matching
	sub    string
	weight float64
}

func en(pattern string, w float64) keyword {
	return keyword{re: regexp.MustCompile(`(?i)\b(?:` + pattern + `)\b`), weight: w}
}
func am(sub string, w float64) keyword { return keyword{sub: sub, weight: w} }

var typeKeywords = map[string][]keyword{
	Internship: {
		en(`internships?|interns?|internship\s+program`, 3),
		en(`trainee|graduate\s+trainee|apprenticeship`, 2),
		am("ልምምድ", 3), am("ኢንተርንሺፕ", 3),
	},
	Scholarship: {
		en(`scholarships?|fellowships?`, 3),
		en(`fully\s+funded|tuition|bursary|grant\s+for\s+students|master'?s\s+program|phd\s+position`, 2),
		am("ስኮላርሺፕ", 3), am("የትምህርት እድል", 3), am("የትምህርት ዕድል", 3),
	},
	Job: {
		en(`vacanc(?:y|ies)|we\s*(?:'re|are)\s+hiring|job\s+opening|position|recruit(?:ing|ment)|full[\s-]time|part[\s-]time|salary`, 2),
		en(`jobs?|hiring|employment|career|wanted|we\s+need`, 1),
		en(`send\s+(?:your\s+)?(?:cv|resume)|cv\s+to`, 2),
		am("ክፍት የስራ ቦታ", 3), am("ክፍት የሥራ ቦታ", 3), am("ቅጥር", 2), am("ደመወዝ", 2), am("ስራ", 1), am("ሥራ", 1),
	},
	Event: {
		en(`webinar|workshop|conference|hackathon|bootcamp|summit|meetup|competition`, 3),
		en(`training|event|seminar|register\s+now|join\s+us`, 1),
		am("ስልጠና", 2), am("ስብሰባ", 2), am("ውድድር", 2), am("ዌቢናር", 3),
	},
}

// tieOrder breaks equal scores: an internship post usually also says "job".
var tieOrder = []string{Internship, Scholarship, Job, Event}

var places = []string{
	"Addis Ababa", "Adama", "Nazret", "Hawassa", "Bahir Dar", "Mekelle", "Gondar", "Dire Dawa",
	"Jimma", "Dessie", "Harar", "Arba Minch", "Debre Birhan", "Debre Markos", "Bishoftu", "Jijiga",
	"Shashemene", "Wolaita Sodo", "Ambo", "Asosa", "Gambella", "Semera", "Nekemte", "Hosaena",
	"Remote", "Hybrid",
	"አዲስ አበባ", "አዳማ", "ሀዋሳ", "ባህር ዳር", "መቀሌ", "ጎንደር", "ድሬ ዳዋ", "ጅማ",
}

// Rules is the keyword classifier. It needs no network and no money, so it
// is the fallback when the LLM is unavailable, and the baseline to compare
// the LLM against.
type Rules struct{}

func (Rules) Classify(_ context.Context, in Input) (Result, error) {
	text := in.Text
	scores := map[string]float64{}
	var total float64
	for typ, kws := range typeKeywords {
		for _, k := range kws {
			if (k.re != nil && k.re.MatchString(text)) || (k.re == nil && strings.Contains(text, k.sub)) {
				scores[typ] += k.weight
				total += k.weight
			}
		}
	}

	r := Result{Type: Other, Classifier: "rules", Title: FirstLine(text), Location: findPlace(text)}
	best := 0.0
	for _, typ := range tieOrder {
		if scores[typ] > best {
			best, r.Type = scores[typ], typ
		}
	}
	switch {
	case best == 0:
		r.Confidence = 0.3 // nothing matched: probably not an opportunity, but unsure
	default:
		// Share of the evidence for the winning type, scaled down: rules are
		// never fully sure.
		r.Confidence = 0.4 + 0.5*best/total
	}
	if r.Type != Other {
		r.Deadline = FindDeadline(text, in.PostedAt)
	}
	return Validate(r, in), nil
}

func findPlace(text string) string {
	lower := strings.ToLower(text)
	for _, p := range places {
		if strings.Contains(lower, strings.ToLower(p)) {
			return p
		}
	}
	return ""
}
