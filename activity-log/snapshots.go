package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// HolyArrs lists a title's releases only for each episode's newest search,
// so an older search in Recent soon can't show why it grabbed nothing,
// although HolyArrs still keeps its releases. Live Activity therefore reads
// every search as it finishes, while it is still the newest, and keeps a
// short summary in its own data folder. The page receives the summaries
// when it opens.

const (
	snapEvery    = 10 * time.Second
	snapKeep     = 300                 // newest searches kept
	snapMaxAge   = 14 * 24 * time.Hour // HolyArrs cleans its results up after 14 days
	snapRels     = 10                  // example releases kept per reason
	snapFile     = "search-reasons.json"
	snapPageSize = 500
	snapPagesMax = 4
)

// release is one release as HolyArrs lists it with its verdict
// (GET /api/v1/titles/{id}/releases).
type release struct {
	JobID      *int64   `json:"job_id"`
	Name       string   `json:"name"`
	State      string   `json:"state"`
	Size       int64    `json:"size"`
	Seeders    *int     `json:"seeders"`
	SourceName string   `json:"source_name"`
	Outcome    string   `json:"outcome"`
	Points     int      `json:"points"`
	Reasons    []reason `json:"reasons"`
}

type reason struct {
	Code   string `json:"code"`
	Effect string `json:"effect"`
	Text   string `json:"text"`
}

type releasesPage struct {
	Releases     []release `json:"releases"`
	Total        int       `json:"total"`
	RulesChanged bool      `json:"rules_changed"`
}

// verdictOf is the one reason that decided a release: its first failing
// rule, or how it came out when nothing failed. reasons.js does the same.
func verdictOf(r release) (string, reason) {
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

// snapshot is what one search came to, as the page draws it.
type snapshot struct {
	JobID        int64       `json:"job_id"`
	At           time.Time   `json:"at"`
	Total        int         `json:"total"`
	Passed       int         `json:"passed"`
	RulesChanged bool        `json:"rules_changed"`
	Groups       []snapGroup `json:"groups"`
	Closest      *snapRel    `json:"closest,omitempty"`
}

type snapGroup struct {
	Code    string    `json:"code"`
	N       int       `json:"n"`
	Example string    `json:"example,omitempty"`
	Rels    []snapRel `json:"rels"`
}

type snapRel struct {
	Name    string   `json:"name"`
	Source  string   `json:"source,omitempty"`
	Size    int64    `json:"size,omitempty"`
	Seeders *int     `json:"seeders,omitempty"`
	Points  int      `json:"points,omitempty"`
	Fails   []string `json:"fails,omitempty"`
}

func relOf(r release) snapRel {
	s := snapRel{Name: r.Name, Source: r.SourceName, Size: r.Size, Seeders: r.Seeders, Points: r.Points}
	for _, x := range r.Reasons {
		if x.Effect == "fail" {
			s.Fails = append(s.Fails, x.Text)
		}
	}
	return s
}

// summarize sorts one search's releases by the reason that decided them.
func summarize(jobID int64, at time.Time, rels []release, rulesChanged bool) snapshot {
	s := snapshot{JobID: jobID, At: at, Total: len(rels), RulesChanged: rulesChanged, Groups: []snapGroup{}}
	idx := map[string]int{}
	var closest *release
	for i, r := range rels {
		if r.Outcome == "chosen" {
			s.Passed++
		}
		code, why := verdictOf(r)
		gi, ok := idx[code]
		if !ok {
			gi = len(s.Groups)
			idx[code] = gi
			s.Groups = append(s.Groups, snapGroup{Code: code, Example: why.Text})
		}
		g := &s.Groups[gi]
		g.N++
		if len(g.Rels) < snapRels {
			g.Rels = append(g.Rels, relOf(r))
		}
		// The closest miss: stopped by one rule only, with the most points.
		if !strings.HasPrefix(code, "outcome.") && len(relOf(r).Fails) == 1 && (closest == nil || r.Points > closest.Points) {
			closest = &rels[i]
		}
	}
	sort.SliceStable(s.Groups, func(i, j int) bool {
		if s.Groups[i].N != s.Groups[j].N {
			return s.Groups[i].N > s.Groups[j].N
		}
		return s.Groups[i].Code < s.Groups[j].Code
	})
	if closest != nil && s.Passed == 0 {
		c := relOf(*closest)
		s.Closest = &c
	}
	return s
}

// searchSeen is the part of a finished search the watcher reads
// (GET /api/v1/searches).
type searchSeen struct {
	JobID   int64      `json:"job_id"`
	State   string     `json:"state"`
	TitleID *int64     `json:"title_id"`
	Found   int        `json:"found"`
	Outcome string     `json:"outcome"`
	EndedAt *time.Time `json:"ended_at"`
}

func worthKeeping(s searchSeen) bool {
	if s.State != "done" || s.TitleID == nil || s.Found == 0 {
		return false
	}
	switch s.Outcome {
	case "none", "chosen", "held", "shown":
		return true
	}
	return false
}

// snapStore keeps the summaries, newest first, in the plugin's data folder.
type snapStore struct {
	mu    sync.Mutex
	path  string
	snaps map[int64]snapshot
	tried map[int64]bool // read once and found nothing: don't ask again
	now   func() time.Time
}

func newSnapStore(dir string) *snapStore {
	s := &snapStore{snaps: map[int64]snapshot{}, tried: map[int64]bool{}, now: time.Now}
	if dir != "" {
		s.path = filepath.Join(dir, snapFile)
		if b, err := os.ReadFile(s.path); err == nil {
			var list []snapshot
			if json.Unmarshal(b, &list) == nil {
				for _, x := range list {
					s.snaps[x.JobID] = x
				}
			}
		}
	}
	return s
}

func (s *snapStore) has(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.snaps[id]
	return ok || s.tried[id]
}

func (s *snapStore) markTried(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tried[id] = true
}

// add keeps a summary and drops the oldest past snapKeep or snapMaxAge.
func (s *snapStore) add(x snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snaps[x.JobID] = x
	s.trimLocked()
}

func (s *snapStore) trimLocked() {
	cut := s.now().Add(-snapMaxAge)
	kept := 0
	for _, x := range s.sortedLocked() {
		if kept >= snapKeep || x.At.Before(cut) {
			delete(s.snaps, x.JobID)
			continue
		}
		kept++
	}
	if len(s.tried) > 5000 {
		s.tried = map[int64]bool{}
	}
}

// sortedLocked lists the summaries, newest search first.
func (s *snapStore) sortedLocked() []snapshot {
	list := make([]snapshot, 0, len(s.snaps))
	for _, x := range s.snaps {
		list = append(list, x)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].JobID > list[j].JobID })
	return list
}

// all is every summary, keyed by search job, for the page.
func (s *snapStore) all() map[string]snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trimLocked()
	out := make(map[string]snapshot, len(s.snaps))
	for id, x := range s.snaps {
		out[fmt.Sprint(id)] = x
	}
	return out
}

// save writes the summaries to the data folder; a crash mid-write leaves the old file.
func (s *snapStore) save() error {
	if s.path == "" {
		return nil
	}
	s.mu.Lock()
	b, err := json.Marshal(s.sortedLocked())
	s.mu.Unlock()
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// watchSearches reads each finished search once, while it is the newest.
func (a *app) watchSearches(ctx context.Context) {
	failing := false
	for {
		err := a.readNewSearches(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil && !failing:
			a.log.Printf("could not read finished searches yet: %v", err)
			failing = true
		case err == nil && failing:
			a.log.Print("reading finished searches again")
			failing = false
		}
		if !sleep(ctx, snapEvery) {
			return
		}
	}
}

func (a *app) readNewSearches(ctx context.Context) error {
	var list struct {
		Recent []searchSeen `json:"recent"`
	}
	if err := a.ha.getJSON(ctx, "/api/v1/searches?limit=100", &list); err != nil {
		return err
	}
	// One read per title covers all of its new searches.
	byTitle := map[int64][]searchSeen{}
	for _, s := range list.Recent {
		if worthKeeping(s) && !a.snaps.has(s.JobID) {
			byTitle[*s.TitleID] = append(byTitle[*s.TitleID], s)
		}
	}
	titles := make([]int64, 0, len(byTitle))
	for id := range byTitle {
		titles = append(titles, id)
	}
	sort.Slice(titles, func(i, j int) bool { return titles[i] > titles[j] })
	added := 0
	for _, tid := range titles {
		page, err := a.releasesOf(ctx, tid)
		if err != nil {
			if errors.Is(err, errRefused) {
				return err
			}
			a.log.Printf("title %d: %v", tid, err)
			continue
		}
		for _, s := range byTitle[tid] {
			var mine []release
			for _, r := range page.Releases {
				if r.JobID != nil && *r.JobID == s.JobID {
					mine = append(mine, r)
				}
			}
			if len(mine) == 0 {
				a.snaps.markTried(s.JobID)
				continue
			}
			at := time.Now()
			if s.EndedAt != nil {
				at = *s.EndedAt
			}
			a.snaps.add(summarize(s.JobID, at, mine, page.RulesChanged))
			added++
		}
		if !sleep(ctx, 200*time.Millisecond) { // stay light during nightly searches
			return ctx.Err()
		}
	}
	if added > 0 {
		if err := a.snaps.save(); err != nil {
			a.log.Printf("could not save search reasons: %v", err)
		}
	}
	return nil
}

// releasesOf reads the releases of a title's newest searches, page by page.
func (a *app) releasesOf(ctx context.Context, titleID int64) (releasesPage, error) {
	var all releasesPage
	for p := 0; p < snapPagesMax; p++ {
		q := url.Values{"limit": {fmt.Sprint(snapPageSize)}, "offset": {fmt.Sprint(p * snapPageSize)}}
		var one releasesPage
		if err := a.ha.getJSON(ctx, fmt.Sprintf("/api/v1/titles/%d/releases?%s", titleID, q.Encode()), &one); err != nil {
			return all, err
		}
		if p == 0 {
			all = one
		} else {
			all.Releases = append(all.Releases, one.Releases...)
		}
		if len(one.Releases) < snapPageSize || len(all.Releases) >= one.Total {
			break
		}
	}
	return all, nil
}
