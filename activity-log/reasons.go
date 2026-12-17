package main

// The words Live Activity uses for the reasons HolyArrs gives when it turns
// a release down. The page receives them (page.go) and shows them when a
// search in Recent is opened.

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

// reasonWords is what the page receives.
type reasonWords struct {
	Labels     map[string]label `json:"labels"`
	StepLabels map[string]label `json:"step_labels"`
}

var reasons = reasonWords{Labels: labels, StepLabels: stepLabels}
