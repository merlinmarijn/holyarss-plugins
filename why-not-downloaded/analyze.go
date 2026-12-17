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

// label is how a reason code reads to a person: a short name, and Why, the
// end of a sentence that starts with a count ("112 were in the wrong
// language"). Why is written for many; says turns it for one.
type label struct {
	Name string `json:"name"`
	Why  string `json:"why"`
	Fix  string `json:"fix,omitempty"` // where to change it, when known
}

const (
	fixPickRules = "Settings > Pick rules"
	fixSources   = "Settings > Sources"
	fixDownload  = "Settings > Downloaders"
	fixTurned    = "Downloads > Turned down"
)

// labels name the reason codes HolyArrs gives (mediafiles/judge*.go) plus
// the plugin's own outcome groups. Unknown codes fall back by step.
var labels = map[string]label{
	"hard.language":              {"Wrong language", "were in the wrong language", fixPickRules},
	"hard.size":                  {"Wrong size", "were too big or too small", fixPickRules},
	"hard.size_mismatch":         {"Suspiciously small", "were too small for what they claim to hold", ""},
	"hard.seeders":               {"Too few seeders", "had too few seeders", fixPickRules},
	"hard.seeders_claimed":       {"Seeders not trusted", "had seeder counts HolyArrs does not trust", ""},
	"hard.blocked_group":         {"Blocked group", "came from a blocked release group", fixPickRules},
	"hard.never":                 {"Never rule", "matched one of your Never rules", fixPickRules},
	"hard.gate":                  {"Too early", "came out before the title's release date", ""},
	"hard.policy_reject":         {"Release policy", "were rejected by a release policy plugin", "Plugins"},
	"hard.safety":                {"Safety check", "failed a safety check", ""},
	"hard.turned_down":           {"Turned down before", "were turned down before", fixTurned},
	"hard.french_version":        {"French version rule", "broke the French version rule", fixPickRules},
	"turned_down.reason":         {"Turned down before", "were turned down before", fixTurned},
	"step.not_allowed":           {"Quality not allowed", "were a quality your pick rules do not allow", fixPickRules},
	"step.none":                  {"Unknown quality", "were a quality not in your pick rules", fixPickRules},
	"points.below_min":           {"Too few points", "scored too few points", fixPickRules},
	"match.title":                {"Other title", "were for a different title", ""},
	"match.none":                 {"No match", "could not be matched to this title", ""},
	"match.no_wanted_slot":       {"Not wanted", "were for episodes HolyArrs is not looking for", ""},
	"match.needs_hand_pick":      {"Needs a hand pick", "need you to pick them by hand", "Choose a release"},
	"match.episode":              {"Wrong episodes", "held the wrong episodes", ""},
	"match.episode_past_end":     {"Past the season's end", "named an episode past the season's end", ""},
	"match.year_near":            {"Wrong year", "had the wrong year", ""},
	"match.pack_share":           {"Season pack rule", "broke the season pack rule", fixPickRules},
	"match.turned_down_some":     {"Holds turned-down episodes", "hold episodes you turned down before", ""},
	"better.not_better":          {"Not better", "were no better than the file you have", ""},
	"better.lower_step":          {"Lower quality", "were lower quality than the file you have", ""},
	"better.same_release":        {"Same release", "were the same release as your file", ""},
	"better.good_enough_already": {"Good enough already", "were skipped because your file is good enough", fixPickRules},
	"better.under_min":           {"Upgrade too small", "were too small an upgrade", fixPickRules},
	"copy.edition":               {"Wrong edition", "were the wrong edition", ""},
	"copy.audio_language_hint":   {"Audio language", "had the wrong audio language", ""},
	"rank.no_downloader":         {"No downloader", "had no downloader to send them to", fixDownload},
	"rank.source_limit":          {"Source limit", "hit a Source's limit", fixSources},
	"outcome.chosen":             {"Passed", "passed your pick rules", ""},
	"outcome.held":               {"Waiting", "passed and are waiting before the grab", fixPickRules},
	"outcome.passed_over":        {"Lost to a better one", "passed but lost to a better release", ""},
	"outcome.refused":            {"Turned down", "were turned down", ""},
}

// stepLabels stand in for codes HolyArrs added after this plugin.
var stepLabels = map[string]label{
	"hard":   {"Broke a rule", "broke one of your pick rules", fixPickRules},
	"match":  {"No match", "did not match what HolyArrs looks for", ""},
	"better": {"Not an upgrade", "were not an upgrade", ""},
	"step":   {"Quality not allowed", "were a quality your pick rules do not allow", fixPickRules},
	"points": {"Too few points", "scored too few points", fixPickRules},
	"copy":   {"Wrong copy", "were the wrong copy", ""},
	"wait":   {"Waiting", "are waiting", ""},
	"rank":   {"Not ranked", "were not ranked", ""},
	"parse":  {"Unreadable name", "had names HolyArrs could not read", ""},
}

func labelOf(code string) label {
	if l, ok := labels[code]; ok {
		return l
	}
	step, _, _ := strings.Cut(code, ".")
	if l, ok := stepLabels[step]; ok {
		return l
	}
	return label{Name: code, Why: "stopped on " + code}
}

// says writes "n <why>", turning the verb for one ("1 was in the wrong language").
func says(n int, why string) string {
	if n == 1 {
		for _, v := range [][2]string{{"were ", "was "}, {"are ", "is "}, {"need ", "needs "}, {"hold ", "holds "}, {"hit ", "hit "}} {
			if strings.HasPrefix(why, v[0]) {
				why = v[1] + why[len(v[0]):]
				break
			}
		}
	}
	return fmt.Sprintf("%d %s", n, why)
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
	cardTitle   = "Why not downloaded?"
	rowsMax     = 20
	cardReasons = 3
	textMax     = 200
	valueMax    = 12
	detailLink  = "/plugins/why-not-downloaded/why"
)

// buildCard tells a summary as a few plain sentences: what the searches
// found, the top reasons, the closest miss. Names of releases and Sources
// stay off it unless showNames: everyone who can open the title sees the
// section, while only library managers may read releases.
func buildCard(s summary, now time.Time, showNames bool) card {
	c := card{Title: cardTitle}
	add := func(r cardRow) { c.Rows = append(c.Rows, r) }

	ago := when("", ptr(s.Newest), now)
	if s.Releases == 0 && s.Last != nil {
		ago = when("", s.Last.At, now)
	}
	sub := strings.TrimSpace(ago)
	if len(s.Waiting) > 0 {
		sub = join(sub, "still missing: "+listShort(s.Waiting, 4))
	}

	switch {
	case s.Releases == 0 && s.Running:
		add(cardRow{Text: "HolyArrs is searching for this now.", Sub: join("The reasons show here once it ends", listShort(s.Waiting, 4))})
	case s.Releases == 0 && s.GateClosed != "":
		add(cardRow{Text: "HolyArrs has not searched for this yet.", Sub: s.GateClosed})
	case s.Releases == 0 && s.Last != nil && s.Last.Failed:
		add(cardRow{Text: "The last search failed, so nothing was found.", Sub: join(sub, "check Settings > Sources")})
	case s.Releases == 0 && s.Last != nil:
		t := "The last search found no releases at all."
		if s.Last.Dropped > 0 {
			t = fmt.Sprintf("The last search found nothing; %s could not be read because a Source failed.", plural(s.Last.Dropped, "result", "results"))
		}
		add(cardRow{Text: t, Sub: sub})
	case s.Releases == 0:
		add(cardRow{Text: "There are no search results to explain.", Sub: "HolyArrs has not searched yet, or the results are over 14 days old."})
	case s.Pickable > 0:
		add(cardRow{Text: fmt.Sprintf("HolyArrs found %s; %d passed your pick rules.", plural(s.Releases, "release", "releases"), s.Pickable), Sub: sub})
	case s.Held > 0:
		add(cardRow{Text: fmt.Sprintf("HolyArrs found %s; %d %s waiting a little before the grab.", plural(s.Releases, "release", "releases"), s.Held, isAre(s.Held)), Sub: sub})
	case s.Releases == 1:
		add(cardRow{Text: "HolyArrs found 1 release, but it did not pass your pick rules.", Sub: sub})
	default:
		add(cardRow{Text: fmt.Sprintf("HolyArrs found %d releases, but none passed your pick rules.", s.Releases), Sub: sub})
	}

	// Things that stop every grab come before the reasons.
	if s.NoDownloader != "" {
		add(cardRow{Text: "No downloader takes " + s.NoDownloader + " releases, so none can be sent.", Sub: "Add one in " + fixDownload + "."})
	}
	if s.GateClosed != "" && s.Releases > 0 {
		add(cardRow{Text: "HolyArrs does not search for this on its own yet.", Sub: s.GateClosed})
	}
	if s.RulesChanged {
		add(cardRow{Text: "Your pick rules changed after this search.", Sub: "Search again to see what the new rules say."})
	}

	shown, other := 0, 0
	for _, g := range s.Groups {
		if shown == cardReasons {
			other += g.Count
			continue
		}
		shown++
		row := cardRow{Value: count(g.Count), Text: strings.TrimPrefix(says(g.Count, g.Label.Why), fmt.Sprint(g.Count)+" "), Sub: g.Example}
		if g.Label.Fix != "" {
			row.Sub = join(row.Sub, "change in "+g.Label.Fix)
		}
		add(row)
	}
	if other > 0 {
		add(cardRow{Value: "+" + count(other), Text: "for other reasons", Sub: "See them all on the breakdown page."})
	}

	if s.Closest != nil && s.Pickable == 0 && s.Releases > 1 {
		why := strings.TrimPrefix(says(1, labelOf(s.ClosestWhy.Code).Why), "1 ")
		sub := s.ClosestWhy.Text
		if showNames {
			sub = join(s.Closest.Name, sub)
		}
		add(cardRow{Text: "The closest one failed only because it " + why + ".", Sub: sub})
	}

	add(cardRow{Text: "See every search and why", Sub: "Needs the right to manage the Library.", Link: detailLink})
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

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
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
