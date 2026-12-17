package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// What HolyArrs answers. Only the fields the plugin reads are listed.

type reason struct {
	Code   string `json:"code"`   // "step.rule", e.g. "hard.language"
	Effect string `json:"effect"` // pass, fail, add, subtract, warn, hold, rank
	Text   string `json:"text"`
}

type release struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	State      string    `json:"state"`
	SourceName string    `json:"source_name"`
	SlotID     *int64    `json:"slot_id"`
	SlotIDs    []int64   `json:"slot_ids"`
	Episode    string    `json:"episode"`
	Outcome    string    `json:"outcome"` // chosen, held, passed_over, refused
	Passed     bool      `json:"passed"`
	Points     int       `json:"points"`
	Reasons    []reason  `json:"reasons"`
	CreatedAt  time.Time `json:"created_at"`
}

// slots are the Slots a release was judged for; none when it matched nothing.
func (r release) slots() []int64 {
	if len(r.SlotIDs) > 0 {
		return r.SlotIDs
	}
	if r.SlotID != nil {
		return []int64{*r.SlotID}
	}
	return nil
}

type lastSearch struct {
	At        *time.Time `json:"at"`
	Failed    bool       `json:"failed"`
	Found     int        `json:"found"`
	Dropped   int        `json:"dropped"`
	DroppedBy []string   `json:"dropped_sources"`
}

type releasesAnswer struct {
	Releases     []release   `json:"releases"`
	Total        int         `json:"total"`
	RulesChanged bool        `json:"rules_changed"`
	Running      []int64     `json:"running_job_ids"`
	LastSearch   *lastSearch `json:"last_search"`
}

type slotInfo struct {
	ID    int64  `json:"id"`
	State string `json:"state"`
}

type titleInfo struct {
	ID           int64      `json:"id"`
	Kind         string     `json:"kind"` // movie, show, artist
	Name         string     `json:"name"`
	GateOpen     bool       `json:"gate_open"`
	GateReason   string     `json:"gate_reason"`
	NoDownloader string     `json:"no_downloader"`
	Slots        []slotInfo `json:"slots"`
}

type episode struct {
	Season  int        `json:"season"`
	Episode int        `json:"episode"`
	Slots   []slotInfo `json:"slots"`
}

// waitingStates are Slot states where HolyArrs still looks for a copy and
// has none on its way.
var waitingStates = map[string]bool{"wanted": true, "needs_a_decision": true, "failed": true, "rejected": true}

// label is how a reason code reads to a person.
type label struct {
	Name string `json:"name"`
	Fix  string `json:"fix,omitempty"` // where to change it, when known
}

const (
	fixPickRules = "Settings > Pick rules"
	fixSources   = "Settings > Sources"
	fixDownload  = "Settings > Downloaders"
)

// labels name the reason codes HolyArrs gives (mediafiles/judge*.go) plus
// the plugin's own outcome groups. Unknown codes fall back by step.
var labels = map[string]label{
	"hard.language":              {"Wrong language", fixPickRules},
	"hard.size":                  {"Size outside the allowed range", fixPickRules},
	"hard.size_mismatch":         {"Too small for what it says it holds", ""},
	"hard.seeders":               {"Too few seeders", fixPickRules},
	"hard.seeders_claimed":       {"Seeder count not trusted", ""},
	"hard.blocked_group":         {"Blocked release group", fixPickRules},
	"hard.never":                 {"Matches a Never rule", fixPickRules},
	"hard.gate":                  {"Not out yet", "the title's release gate"},
	"hard.policy_reject":         {"Rejected by a release policy plugin", "Plugins"},
	"hard.safety":                {"Failed a safety check", ""},
	"hard.turned_down":           {"Turned down before", "Downloads > Turned down"},
	"hard.french_version":        {"French version rule", fixPickRules},
	"turned_down.reason":         {"Turned down before", "Downloads > Turned down"},
	"step.not_allowed":           {"Quality not allowed", fixPickRules},
	"step.none":                  {"Quality not in your pick rules", fixPickRules},
	"points.below_min":           {"Not enough points", fixPickRules},
	"match.title":                {"Different title", ""},
	"match.none":                 {"Not matched to this title", ""},
	"match.no_wanted_slot":       {"Not for an episode HolyArrs wants", ""},
	"match.needs_hand_pick":      {"Needs a hand pick", "Choose a release"},
	"match.episode":              {"Wrong episodes", ""},
	"match.episode_past_end":     {"Episode past the season's end", ""},
	"match.year_near":            {"Year does not match", ""},
	"match.pack_share":           {"Season pack rule", fixPickRules},
	"match.turned_down_some":     {"Holds episodes turned down before", ""},
	"better.not_better":          {"Not better than your file", ""},
	"better.lower_step":          {"Lower quality than your file", ""},
	"better.same_release":        {"Same release as your file", ""},
	"better.good_enough_already": {"Your file is already good enough", fixPickRules},
	"better.under_min":           {"Upgrade too small", fixPickRules},
	"copy.edition":               {"Wrong edition", ""},
	"copy.audio_language_hint":   {"Audio language", ""},
	"rank.no_downloader":         {"No downloader takes it", fixDownload},
	"rank.source_limit":          {"Source limit reached", fixSources},
	"outcome.chosen":             {"Passed: could be picked", ""},
	"outcome.held":               {"Passed: waiting before grabbing", fixPickRules},
	"outcome.passed_over":        {"Passed, but lost to a better release", ""},
	"outcome.refused":            {"Refused", ""},
}

var stepLabels = map[string]string{
	"hard": "Refused by a rule", "match": "Did not match", "better": "Not an upgrade",
	"step": "Quality not allowed", "points": "Not enough points", "copy": "Wrong copy",
	"wait": "Waiting", "rank": "Not ranked", "parse": "Name not understood",
}

func labelOf(code string) label {
	if l, ok := labels[code]; ok {
		return l
	}
	step, _, _ := strings.Cut(code, ".")
	if s, ok := stepLabels[step]; ok {
		return label{Name: s}
	}
	return label{Name: code}
}

// verdictOf is the one reason that decided a release: its first failing
// rule, or how it came out when nothing failed.
func verdictOf(r release) (code string, why reason) {
	if r.State == "turned_down" {
		for _, x := range r.Reasons {
			if x.Code == "turned_down.reason" {
				return "hard.turned_down", x
			}
		}
		return "hard.turned_down", reason{}
	}
	for _, x := range r.Reasons {
		if x.Effect == "fail" {
			if x.Code == "turned_down.reason" {
				return "hard.turned_down", x
			}
			return x.Code, x
		}
	}
	switch r.Outcome {
	case "chosen", "held", "passed_over":
		return "outcome." + r.Outcome, reason{}
	}
	return "outcome.refused", reason{}
}

func fails(r release) int {
	n := 0
	for _, x := range r.Reasons {
		if x.Effect == "fail" {
			n++
		}
	}
	return n
}

// group is one reason and the releases it stopped.
type group struct {
	Code    string
	Label   label
	Count   int
	Example string // the rule's own words for the first release in it
}

// summary is what the newest searches of a title came to.
type summary struct {
	Kind         string
	Waiting      []string // episode labels (shows) still without a copy
	WaitingSlots int
	Releases     int
	Pickable     int
	Held         int
	Groups       []group
	Closest      *release // refused by one rule only, the most points
	ClosestWhy   reason
	Newest       time.Time
	RulesChanged bool
	Running      bool
	Last         *lastSearch
	GateClosed   string // why the title is not searched yet
	NoDownloader string
}

// summarize sorts a title's releases by what stopped them. waitingOnly
// keeps the summary to Slots that still need a copy; upgrades adds Slots
// that look for a better one. It reports false when there is nothing to say.
func summarize(t titleInfo, eps []episode, ra releasesAnswer, waitingOnly, upgrades bool) (summary, bool) {
	s := summary{Kind: t.Kind, RulesChanged: ra.RulesChanged, Running: len(ra.Running) > 0, Last: ra.LastSearch, NoDownloader: t.NoDownloader}
	if !t.GateOpen && t.GateReason != "" {
		s.GateClosed = t.GateReason
	}
	wants := func(state string) bool { return waitingStates[state] || upgrades && state == "better_wanted" }

	waiting := map[int64]bool{}
	known := false // whether HolyArrs told us the title's Slots
	for _, sl := range t.Slots {
		known = true
		if wants(sl.State) {
			waiting[sl.ID] = true
		}
	}
	for _, e := range eps {
		hit := false
		for _, sl := range e.Slots {
			known = true
			if wants(sl.State) {
				waiting[sl.ID] = true
				hit = true
			}
		}
		if hit {
			s.Waiting = append(s.Waiting, fmt.Sprintf("S%02dE%02d", e.Season, e.Episode))
		}
	}
	s.WaitingSlots = len(waiting)

	var rels []release
	for _, r := range ra.Releases {
		sl := r.slots()
		if !waitingOnly || !known || len(sl) == 0 || slices.ContainsFunc(sl, func(id int64) bool { return waiting[id] }) {
			rels = append(rels, r)
		}
	}
	for _, r := range rels {
		if r.Outcome == "chosen" {
			s.Pickable++
		}
	}
	// Nothing missing: stay quiet unless the owner wants every title.
	if waitingOnly {
		if known && len(waiting) == 0 {
			return s, false
		}
		if !known && s.Pickable > 0 {
			return s, false
		}
	}
	if len(rels) == 0 && s.Last == nil && s.GateClosed == "" && s.NoDownloader == "" && !s.Running {
		return s, false
	}

	s.Releases = len(rels)
	byCode := map[string]*group{}
	for _, r := range rels {
		if r.CreatedAt.After(s.Newest) {
			s.Newest = r.CreatedAt
		}
		code, why := verdictOf(r)
		if code == "outcome.held" {
			s.Held++
		}
		g := byCode[code]
		if g == nil {
			g = &group{Code: code, Label: labelOf(code), Example: exampleOf(code, why)}
			byCode[code] = g
		}
		g.Count++
		if !strings.HasPrefix(code, "outcome.") && fails(r) == 1 && (s.Closest == nil || r.Points > s.Closest.Points) {
			c := r
			s.Closest, s.ClosestWhy = &c, why
		}
	}
	for _, g := range byCode {
		s.Groups = append(s.Groups, *g)
	}
	sort.Slice(s.Groups, func(i, j int) bool {
		if s.Groups[i].Count != s.Groups[j].Count {
			return s.Groups[i].Count > s.Groups[j].Count
		}
		return s.Groups[i].Code < s.Groups[j].Code
	})
	return s, true
}

// exampleOf is a rule's own words, without release names (rank lines name
// the winner).
func exampleOf(code string, why reason) string {
	if strings.HasPrefix(code, "rank.") || strings.HasPrefix(code, "outcome.") {
		return ""
	}
	return why.Text
}

// card is a title section as HolyArrs draws it (plugins/hooks/validate.go).
type card struct {
	Title string    `json:"title"`
	Rows  []cardRow `json:"rows"`
}

type cardRow struct {
	Value   string `json:"value,omitempty"`
	Text    string `json:"text"`
	Sub     string `json:"sub,omitempty"`
	TitleID int64  `json:"title_id,omitempty"`
	Link    string `json:"link,omitempty"`
}

const (
	cardTitle  = "Why not downloaded?"
	rowsMax    = 20
	groupsMax  = 8
	textMax    = 200
	valueMax   = 12
	detailLink = "/plugins/why-not-downloaded/why"
)

// buildCard writes a summary as a title section. Names of releases and
// Sources stay off it unless showNames: everyone who can open the title
// sees the section, while only library managers may read releases.
func buildCard(s summary, now time.Time, showNames bool) card {
	c := card{Title: cardTitle}
	add := func(r cardRow) {
		if len(c.Rows) < rowsMax-1 { // keep the last row for the link
			c.Rows = append(c.Rows, r)
		}
	}

	var head cardRow
	switch {
	case s.Releases == 0 && s.Running:
		head = cardRow{Text: "Searching now", Sub: "Reasons show here once the search ends."}
	case s.Releases == 0 && s.GateClosed != "":
		head = cardRow{Text: "Not searched yet", Sub: s.GateClosed}
	case s.Releases == 0 && s.Last != nil && s.Last.Failed:
		head = cardRow{Value: "0", Text: "The last search failed", Sub: when("Searched", s.Last.At, now)}
	case s.Releases == 0 && s.Last != nil:
		sub := when("Searched", s.Last.At, now)
		if s.Last.Dropped > 0 {
			sub = join(sub, plural(s.Last.Dropped, "result", "results")+" dropped by Sources that failed")
		}
		head = cardRow{Value: "0", Text: "The last search found nothing", Sub: sub}
	case s.Releases == 0:
		head = cardRow{Text: "No search results kept", Sub: "Not searched yet, or the results are over 14 days old and were cleaned up."}
	case s.Pickable > 0:
		head = cardRow{Value: count(s.Releases), Text: fmt.Sprintf("found; %d passed your pick rules", s.Pickable)}
	case s.Held > 0:
		head = cardRow{Value: count(s.Releases), Text: fmt.Sprintf("found; %d waiting before the grab", s.Held)}
	default:
		head = cardRow{Value: count(s.Releases), Text: "found; none passed your pick rules"}
	}
	if s.Releases > 0 {
		head.Sub = join(head.Sub, when("Results from", ptr(s.Newest), now))
		if s.Running {
			head.Sub = join(head.Sub, "a new search is running")
		}
	}
	if len(s.Waiting) > 0 {
		head.Sub = join(head.Sub, "waiting: "+listShort(s.Waiting, 4))
	}
	add(head)

	if s.NoDownloader != "" {
		add(cardRow{Text: "No downloader takes " + s.NoDownloader + " releases", Sub: "Add one under " + fixDownload + "."})
	}
	if s.GateClosed != "" && s.Releases > 0 {
		add(cardRow{Text: "Not searched automatically yet", Sub: s.GateClosed})
	}
	if s.RulesChanged {
		add(cardRow{Text: "Pick rules changed since this search", Sub: "Search again to see what the current rules say."})
	}

	shown := 0
	other := 0
	for _, g := range s.Groups {
		if shown == groupsMax {
			other += g.Count
			continue
		}
		shown++
		sub := g.Example
		if g.Label.Fix != "" {
			sub = join(sub, "change in "+g.Label.Fix)
		}
		add(cardRow{Value: count(g.Count), Text: g.Label.Name, Sub: sub})
	}
	if other > 0 {
		add(cardRow{Value: count(other), Text: "Other reasons", Sub: "See the full breakdown."})
	}

	if s.Closest != nil && s.Pickable == 0 {
		sub := s.ClosestWhy.Text
		if showNames {
			sub = join(sub, s.Closest.Name)
		}
		add(cardRow{Value: fmt.Sprintf("%d pts", s.Closest.Points), Text: "Closest: failed only on " + lower(labelOf(s.ClosestWhy.Code).Name), Sub: sub})
	}
	if showNames && s.Last != nil && len(s.Last.DroppedBy) > 0 {
		add(cardRow{Text: "Sources that failed", Sub: listShort(s.Last.DroppedBy, 5)})
	}

	c.Rows = append(c.Rows, cardRow{Text: "Open the full breakdown", Sub: "Every release with its reasons. Needs library manager rights.", Link: detailLink})
	for i := range c.Rows {
		c.Rows[i].Text = clean(c.Rows[i].Text, textMax)
		c.Rows[i].Sub = clean(c.Rows[i].Sub, textMax)
		c.Rows[i].Value = clean(c.Rows[i].Value, valueMax)
		if c.Rows[i].Text == "" {
			c.Rows[i].Text = "-"
		}
	}
	return c
}

// clean makes s plain one-line text HolyArrs accepts: no markup, at most n characters.
func clean(s string, n int) string {
	s = strings.NewReplacer("<", "‹", ">", "›", "\r", " ", "\n", " ", "\t", " ").Replace(s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func count(n int) string {
	if n > 99999 {
		return "99999+"
	}
	return fmt.Sprint(n)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func join(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + " · " + b
}

func lower(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if len(r) > 1 && r[1] >= 'A' && r[1] <= 'Z' { // keep "TV", "HD"
		return s
	}
	return strings.ToLower(string(r[:1])) + string(r[1:])
}

func listShort(xs []string, n int) string {
	if len(xs) <= n {
		return strings.Join(xs, ", ")
	}
	return strings.Join(xs[:n], ", ") + fmt.Sprintf(" +%d more", len(xs)-n)
}

func ptr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// when says how long ago t was, in plain words.
func when(prefix string, t *time.Time, now time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	d := now.Sub(*t)
	var ago string
	switch {
	case d < time.Minute:
		ago = "just now"
	case d < time.Hour:
		ago = plural(int(d/time.Minute), "minute", "minutes") + " ago"
	case d < 48*time.Hour:
		ago = plural(int(d/time.Hour), "hour", "hours") + " ago"
	default:
		ago = plural(int(d/(24*time.Hour)), "day", "days") + " ago"
	}
	return prefix + " " + ago
}
