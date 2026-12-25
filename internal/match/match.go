// Package match decides which opportunities suit a student, using simple
// filters (type, field, location), as the design asks: no AI per user, so it
// is free, fast and explainable. Each opportunity is classified once and
// matched against every user here.
package match

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Interest is one of a user's goals.
type Interest struct {
	Types    []string // internship, job, scholarship, event
	Field    string   // a Field ID, or "any"
	Location string   // a Location ID, or "any"
}

// Opportunity is a classified post as seen by matching and the digest.
type Opportunity struct {
	ID           int64
	Type         string
	Title        string
	Organization string
	Location     string
	Deadline     *time.Time
	Text         string // original post text, for field matching
	Link         string // link to the post in a channel the user follows
	ChannelID    int64  // that channel's database ID
}

// Option is a choice shown as a button.
type Option struct {
	ID    string
	Label string
}

// Types a user can follow, in display order.
var Types = []Option{
	{"internship", "Internships"},
	{"job", "Jobs"},
	{"scholarship", "Scholarships"},
	{"event", "Trainings & events"},
}

type field struct {
	Option
	re *regexp.Regexp
}

// fieldDefs: each field is a set of words. "IT" is matched case-sensitively
// so the English word "it" does not count.
var fieldDefs = []field{
	{Option{"it", "IT & software"}, regexp.MustCompile(`\bIT\b|\bICT\b|(?i:\b(?:software|developer|programm(?:er|ing)|computer\s+science|data\s+(?:analyst|scien\w*|engineer)|network\s+(?:engineer|admin\w*)|web\s+(?:developer|design\w*)|front[\s-]?end|back[\s-]?end|full[\s-]?stack|devops|cyber\s*security|machine\s+learning|python|javascript|golang|android|database\s+admin\w*|system\s+admin\w*)\b|ሶፍትዌር|ኮምፒውተር)`)},
	{Option{"engineering", "Engineering"}, regexp.MustCompile(`(?i)\b(?:(?:civil|mechanical|electrical|chemical|industrial|construction)\s+engineer\w*|architect(?:ure)?|surveyor|site\s+engineer|quantity\s+surveyor)\b|ምህንድስና|መሐንዲስ`)},
	{Option{"business", "Business & finance"}, regexp.MustCompile(`(?i)\b(?:accountant|accounting|finance\s+officer|banking|audit(?:or)?|economics|economist|marketing|sales|business\s+(?:administration|development)|procurement|cashier|human\s+resources?)\b|ሂሳብ|ሽያጭ`)},
	{Option{"health", "Health & medicine"}, regexp.MustCompile(`(?i)\b(?:public\s+health|health\s+(?:officer|science\w*|extension)|healthcare|nurse|nursing|pharmac(?:y|ist)|physician|medical\s+(?:doctor|laboratory)|midwi(?:fe|ves|fery)|clinical)\b|ነርስ`)},
	{Option{"agriculture", "Agriculture & environment"}, regexp.MustCompile(`(?i)\b(?:agricultur\w*|agronom\w*|veterinar\w*|livestock|forestry|environmental\s+scien\w*|natural\s+resource\w*)\b|ግብርና`)},
	{Option{"social", "Law, education & social sciences"}, regexp.MustCompile(`(?i)\b(?:lawyer|legal\s+(?:officer|advisor)|law\s+graduates?|teacher|teaching|lecturer|journalis\w+|social\s+work\w*|sociology|psychology|development\s+studies)\b|መምህር`)},
}

// Fields a user can choose, plus "any".
var Fields = func() []Option {
	opts := make([]Option, 0, len(fieldDefs)+1)
	for _, f := range fieldDefs {
		opts = append(opts, f.Option)
	}
	return append(opts, Option{"any", "Any field"})
}()

// FieldsIn returns the IDs of fields an opportunity's text mentions.
func FieldsIn(text string) []string {
	var ids []string
	for _, f := range fieldDefs {
		if f.re.MatchString(text) {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

// Locations a user can choose. Each lists the spellings that match it.
var Locations = []Option{
	{"addis", "Addis Ababa"}, {"adama", "Adama"}, {"hawassa", "Hawassa"},
	{"bahirdar", "Bahir Dar"}, {"mekelle", "Mekelle"}, {"diredawa", "Dire Dawa"},
	{"remote", "Remote only"}, {"any", "Anywhere"},
}

var locationNames = map[string][]string{
	"addis":    {"addis", "አዲስ አበባ", "finfinne"},
	"adama":    {"adama", "nazret", "nazareth", "አዳማ", "adaamaa"},
	"hawassa":  {"hawassa", "awassa", "ሀዋሳ", "ሐዋሳ"},
	"bahirdar": {"bahir dar", "bahirdar", "ባህር ዳር"},
	"mekelle":  {"mekelle", "mekele", "መቀሌ"},
	"diredawa": {"dire dawa", "diredawa", "ድሬ ዳዋ", "ድሬዳዋ"},
}

func isRemote(loc string) bool {
	l := strings.ToLower(loc)
	return strings.Contains(l, "remote") || strings.Contains(l, "online") || strings.Contains(l, "anywhere")
}

// Label returns the display label of an option ID.
func Label(opts []Option, id string) string {
	for _, o := range opts {
		if o.ID == id {
			return o.Label
		}
	}
	return id
}

// Matches reports whether o suits in.
//
//   - Type: o's type must be one the user follows.
//   - Field: if the post names any field, the user's field must be among
//     them. A post that names no field (e.g. "open to all fields") suits
//     everyone.
//   - Location: unknown locations and remote roles suit everyone, so a
//     missing detail never hides an opportunity. Scholarships are usually
//     abroad, so they skip the location filter.
func Matches(in Interest, o Opportunity) bool {
	if !slices.Contains(in.Types, o.Type) {
		return false
	}
	if in.Field != "" && in.Field != "any" {
		if named := FieldsIn(o.Title + "\n" + o.Text); len(named) > 0 && !slices.Contains(named, in.Field) {
			return false
		}
	}
	return locationOK(in.Location, o)
}

func locationOK(want string, o Opportunity) bool {
	if want == "" || want == "any" || o.Type == "scholarship" || strings.TrimSpace(o.Location) == "" {
		return true
	}
	if isRemote(o.Location) {
		return true
	}
	if want == "remote" {
		return false
	}
	l := strings.ToLower(o.Location)
	for _, name := range locationNames[want] {
		if strings.Contains(l, name) {
			return true
		}
	}
	return false
}

// MatchesAny reports whether o suits any of the interests.
func MatchesAny(ins []Interest, o Opportunity) bool {
	for _, in := range ins {
		if Matches(in, o) {
			return true
		}
	}
	return false
}
