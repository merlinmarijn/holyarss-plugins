package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func id(n int64) *int64 { return &n }

func refused(slot int64, code, text string, pts int) release {
	return release{SlotID: id(slot), Outcome: "refused", Points: pts, Name: "Some.Release." + code,
		Reasons: []reason{{Code: "match.title", Effect: "pass", Text: "title matches"}, {Code: code, Effect: "fail", Text: text}}}
}

func TestLoadConfig(t *testing.T) {
	c := loadConfig(func(string) string { return "" })
	if c != (config{WaitingOnly: true}) {
		t.Fatalf("defaults: %+v", c)
	}
	env := map[string]string{envSetting + "SHOW_WHEN": showAlways, envSetting + "INCLUDE_UPGRADES": "true", envSetting + "SHOW_NAMES": "true"}
	c = loadConfig(func(k string) string { return env[k] })
	if c.WaitingOnly || !c.Upgrades || !c.ShowNames {
		t.Fatalf("set: %+v", c)
	}
}

func TestVerdictOf(t *testing.T) {
	for _, tc := range []struct {
		r    release
		want string
	}{
		{refused(1, "hard.language", "German, wants English", 0), "hard.language"},
		{release{Outcome: "chosen", Passed: true}, "outcome.chosen"},
		{release{Outcome: "held", Passed: true}, "outcome.held"},
		{release{Outcome: "passed_over", Passed: true, Reasons: []reason{{Code: "rank.lost", Effect: "rank", Text: "lost to X"}}}, "outcome.passed_over"},
		{release{State: "turned_down", Reasons: []reason{{Code: "turned_down.reason", Effect: "fail", Text: "turned down: fake"}}}, "hard.turned_down"},
		{release{Outcome: "refused"}, "outcome.refused"},
		// The first failing rule decides, not later ones.
		{release{Outcome: "refused", Reasons: []reason{{Code: "hard.size", Effect: "fail"}, {Code: "hard.seeders", Effect: "fail"}}}, "hard.size"},
	} {
		if got, _ := verdictOf(tc.r); got != tc.want {
			t.Errorf("%+v: got %s, want %s", tc.r, got, tc.want)
		}
	}
}

func TestLabelFallback(t *testing.T) {
	if says(1, "were in the wrong language") != "1 was in the wrong language" || says(3, "had too few seeders") != "3 had too few seeders" {
		t.Fatal("says")
	}
	if l := labelOf("hard.something_new"); l.Name != "Broke a rule" {
		t.Fatalf("step fallback: %q", l.Name)
	}
	if l := labelOf("zzz.top"); l.Name != "zzz.top" {
		t.Fatalf("code fallback: %q", l.Name)
	}
}

// A show with one missing episode: 200 releases, none passed.
func showCase() (titleInfo, []episode, releasesAnswer) {
	t := titleInfo{ID: 7, Kind: "show", Name: "Show", GateOpen: true}
	eps := []episode{
		{Season: 1, Episode: 4, Slots: []slotInfo{{ID: 4, State: "in_library"}}},
		{Season: 1, Episode: 5, Slots: []slotInfo{{ID: 5, State: "wanted"}}},
	}
	var rels []release
	for i := 0; i < 112; i++ {
		rels = append(rels, refused(5, "hard.language", "German audio, wants English", i))
	}
	for i := 0; i < 41; i++ {
		rels = append(rels, refused(5, "hard.size", "too small", i))
	}
	for i := 0; i < 30; i++ {
		rels = append(rels, refused(5, "points.below_min", "-20 points, needs 0", -20))
	}
	for i := 0; i < 17; i++ {
		rels = append(rels, release{SlotID: id(5), State: "turned_down", Outcome: "refused"})
	}
	// Releases for the episode already in the Library are left out.
	for i := 0; i < 9; i++ {
		rels = append(rels, refused(4, "hard.seeders", "2 seeders", 0))
	}
	ra := releasesAnswer{Releases: rels, Total: len(rels)}
	return t, eps, ra
}

func TestSummarizeShow(t *testing.T) {
	ti, eps, ra := showCase()
	s, ok := summarize(ti, eps, ra, true, false)
	if !ok {
		t.Fatal("nothing to say")
	}
	if s.Releases != 200 || s.Pickable != 0 || len(s.Waiting) != 1 || s.Waiting[0] != "S01E05" {
		t.Fatalf("summary: releases %d pickable %d waiting %v", s.Releases, s.Pickable, s.Waiting)
	}
	want := []struct {
		code string
		n    int
	}{{"hard.language", 112}, {"hard.size", 41}, {"points.below_min", 30}, {"hard.turned_down", 17}}
	if len(s.Groups) != len(want) {
		t.Fatalf("groups: %+v", s.Groups)
	}
	for i, w := range want {
		if s.Groups[i].Code != w.code || s.Groups[i].Count != w.n {
			t.Fatalf("group %d: %+v, want %s %d", i, s.Groups[i], w.code, w.n)
		}
	}
	if s.Closest == nil || s.Closest.Points != 111 || s.ClosestWhy.Code != "hard.language" {
		t.Fatalf("closest: %+v", s.Closest)
	}
}

func TestSummarizeQuietWhenNothingMissing(t *testing.T) {
	ti := titleInfo{ID: 1, Kind: "movie", GateOpen: true, Slots: []slotInfo{{ID: 1, State: "in_library"}}}
	ra := releasesAnswer{Releases: []release{refused(1, "better.not_better", "not better", 0)}, Total: 1}
	if _, ok := summarize(ti, nil, ra, true, false); ok {
		t.Fatal("a title with its copy should stay quiet")
	}
	if _, ok := summarize(ti, nil, ra, false, false); !ok {
		t.Fatal("show every title: should speak")
	}
	ti.Slots[0].State = "better_wanted"
	if _, ok := summarize(ti, nil, ra, true, true); !ok {
		t.Fatal("upgrades on: a better copy sought should speak")
	}
}

func TestSummarizeArtistWithoutSlots(t *testing.T) {
	ti := titleInfo{ID: 2, Kind: "artist", GateOpen: true}
	ra := releasesAnswer{Releases: []release{{Outcome: "chosen", Passed: true}}, Total: 1}
	if _, ok := summarize(ti, nil, ra, true, false); ok {
		t.Fatal("artist with a passing release should stay quiet")
	}
	ra.Releases[0] = refused(9, "hard.language", "x", 0)
	if _, ok := summarize(ti, nil, ra, true, false); !ok {
		t.Fatal("artist with nothing passing should speak")
	}
}

func TestBuildCardShow(t *testing.T) {
	ti, eps, ra := showCase()
	s, _ := summarize(ti, eps, ra, true, false)
	now := time.Now()
	c := buildCard(s, now, false)
	checkCard(t, c)
	if c.Rows[0].Text != "HolyArrs found 200 releases, but none passed your pick rules." || !strings.Contains(c.Rows[0].Sub, "still missing: S01E05") {
		t.Fatalf("head: %+v", c.Rows[0])
	}
	if c.Rows[1].Text != "were in the wrong language" || c.Rows[1].Value != "112" || !strings.Contains(c.Rows[1].Sub, "Pick rules") {
		t.Fatalf("first group: %+v", c.Rows[1])
	}
	// Three reasons, then the rest in one line.
	if c.Rows[4].Value != "+17" || c.Rows[5].Text != "The closest one failed only because it was in the wrong language." {
		t.Fatalf("rest and closest: %+v %+v", c.Rows[4], c.Rows[5])
	}
	if len(c.Rows) != 7 {
		t.Fatalf("rows: %d", len(c.Rows))
	}
	last := c.Rows[len(c.Rows)-1]
	if last.Link != detailLink {
		t.Fatalf("link row: %+v", last)
	}
	for _, r := range c.Rows {
		if strings.Contains(r.Sub, "Some.Release") || strings.Contains(r.Text, "Some.Release") {
			t.Fatalf("release name on card with show_names off: %+v", r)
		}
	}
	c = buildCard(s, now, true)
	named := false
	for _, r := range c.Rows {
		named = named || strings.Contains(r.Sub, "Some.Release")
	}
	if !named {
		t.Fatal("show_names on: closest release name missing")
	}
}

func TestBuildCardEmptyStates(t *testing.T) {
	now := time.Now()
	at := now.Add(-3 * time.Hour)
	for _, tc := range []struct {
		s    summary
		want string
	}{
		{summary{Last: &lastSearch{At: &at, Dropped: 4}}, "4 results could not be read"},
		{summary{Last: &lastSearch{At: &at}}, "found no releases at all"},
		{summary{Last: &lastSearch{At: &at, Failed: true}}, "failed"},
		{summary{GateClosed: "waits for the digital release"}, "has not searched for this yet"},
		{summary{Running: true}, "searching for this now"},
		{summary{}, "no search results"},
	} {
		c := buildCard(tc.s, now, false)
		checkCard(t, c)
		if !strings.Contains(c.Rows[0].Text, tc.want) {
			t.Errorf("%+v: head %q, want %q", tc.s, c.Rows[0].Text, tc.want)
		}
	}
}

func TestBuildCardLimits(t *testing.T) {
	s := summary{Releases: 1000, NoDownloader: "usenet", RulesChanged: true, GateClosed: "x"}
	for i := 0; i < 30; i++ {
		s.Groups = append(s.Groups, group{Code: fmt.Sprintf("hard.r%d", i), Label: label{Name: "x", Why: strings.Repeat("<long> ", 50)}, Count: 30 - i, Example: strings.Repeat("é", 400)})
	}
	c := buildCard(s, time.Now(), false)
	checkCard(t, c)
	if c.Rows[len(c.Rows)-1].Link != detailLink {
		t.Fatal("link row lost when the card is full")
	}
}

// checkCard holds a card to HolyArrs' rules (plugins/hooks/validate.go).
func checkCard(t *testing.T, c card) {
	t.Helper()
	if strings.TrimSpace(c.Title) == "" || len(c.Rows) > 20 {
		t.Fatalf("card: title %q, %d rows", c.Title, len(c.Rows))
	}
	for i, r := range c.Rows {
		for _, s := range []string{r.Text, r.Sub, r.Value} {
			if utf8.RuneCountInString(s) > 200 || strings.ContainsAny(s, "<>\n\r\t") {
				t.Fatalf("row %d: bad text %q", i, s)
			}
		}
		if strings.TrimSpace(r.Text) == "" || utf8.RuneCountInString(r.Value) > 12 {
			t.Fatalf("row %d: %+v", i, r)
		}
	}
	b, _ := json.Marshal(c)
	var back card
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&back); err != nil {
		t.Fatal(err)
	}
}

func TestCardCache(t *testing.T) {
	c := newCardCache()
	var reads atomic.Int32
	slow := make(chan struct{})
	read := func(context.Context) (*card, error) {
		reads.Add(1)
		<-slow
		return &card{Title: "x"}, nil
	}
	// Past the budget with nothing cached: no card yet, read keeps going.
	if got, err := c.get(context.Background(), 1, 20*time.Millisecond, read); got != nil || err == nil {
		t.Fatalf("first: %v %v", got, err)
	}
	// A second ask joins the read in flight.
	go c.get(context.Background(), 1, 20*time.Millisecond, read)
	time.Sleep(40 * time.Millisecond)
	close(slow)
	time.Sleep(20 * time.Millisecond)
	got, err := c.get(context.Background(), 1, time.Second, read)
	if err != nil || got == nil || got.Title != "x" {
		t.Fatalf("cached: %v %v", got, err)
	}
	if n := reads.Load(); n != 1 {
		t.Fatalf("reads: %d", n)
	}
	// Stale: a slow new read hands back the old card in time.
	base := time.Now()
	c.now = func() time.Time { return base.Add(time.Minute) }
	block := make(chan struct{})
	got, err = c.get(context.Background(), 1, 20*time.Millisecond, func(context.Context) (*card, error) { <-block; return &card{Title: "y"}, nil })
	close(block)
	if err != nil || got == nil || got.Title != "x" {
		t.Fatalf("stale stand-in: %v %v", got, err)
	}
}

func TestRecentTitles(t *testing.T) {
	r := &recentTitles{}
	for i := int64(1); i <= 15; i++ {
		r.add(i)
	}
	r.add(10)
	l := r.list()
	if len(l) != recentMax || l[0] != 10 || l[1] != 15 {
		t.Fatalf("recent: %v", l)
	}
}

func TestServeFile(t *testing.T) {
	d := pageData{Labels: labels, StepLabels: stepLabels, Waiting: []string{"wanted"}, Recent: []int64{3, 4}}
	ans := serveFile(job{ID: "1", Op: "file", Payload: json.RawMessage(`{"path":"why.html"}`)}, d)
	if ans.Status != 200 || !strings.HasPrefix(ans.Type, "text/html") {
		t.Fatalf("page: %d %q", ans.Status, ans.Type)
	}
	if bytes.Contains(ans.Body, dataMark) || !bytes.Contains(ans.Body, []byte(`"recent":[3,4]`)) || !bytes.Contains(ans.Body, []byte(`"hard.language"`)) {
		t.Fatal("data was not put into the page")
	}
	for _, p := range []string{"other.html", "../why.html", ""} {
		raw, _ := json.Marshal(map[string]string{"path": p})
		if a := serveFile(job{ID: "2", Op: "file", Payload: raw}, d); a.Status != 404 {
			t.Fatalf("%q: want 404, got %d", p, a.Status)
		}
	}
	if bytes.Count(whyHTML, dataMark) != 1 {
		t.Fatal("data mark must be in the page once")
	}
}

// fakeHolyArrs answers the routes the plugin reads, and the two hooks.
type fakeHolyArrs struct {
	mu      sync.Mutex
	jobs    []job
	answers map[string]json.RawMessage
	pages   []byte
	srv     *httptest.Server
}

func newFake(t *testing.T) *fakeHolyArrs {
	f := &fakeHolyArrs{answers: map[string]json.RawMessage{}}
	ti, eps, ra := showCase()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/titles/7", func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(ti) })
	mux.HandleFunc("GET /api/v1/titles/7/episodes", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"episodes": eps})
	})
	mux.HandleFunc("GET /api/v1/titles/7/releases", func(w http.ResponseWriter, r *http.Request) {
		var off, lim int
		fmt.Sscan(r.URL.Query().Get("offset"), &off)
		fmt.Sscan(r.URL.Query().Get("limit"), &lim)
		page := ra
		page.Releases = ra.Releases[min(off, len(ra.Releases)):min(off+lim, len(ra.Releases))]
		json.NewEncoder(w).Encode(page)
	})
	mux.HandleFunc("GET /api/v1/titles/8", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("PUT "+pagesHook, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.pages, _ = io.ReadAll(r.Body)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	next := func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		hook := r.URL.Path
		for i, j := range f.jobs {
			if (j.Op == "section") == (hook == sectionsHook) {
				f.jobs = append(f.jobs[:i], f.jobs[i+1:]...)
				json.NewEncoder(w).Encode(j)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
	answer := func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Job  string          `json:"job"`
			Data json.RawMessage `json:"data"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.answers[in.Job] = in.Data
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}
	mux.HandleFunc("GET "+pagesHook, next)
	mux.HandleFunc("GET "+sectionsHook, next)
	mux.HandleFunc("POST "+pagesHook, answer)
	mux.HandleFunc("POST "+sectionsHook, answer)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeHolyArrs) answer(id string) (json.RawMessage, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.answers[id]
	return a, ok
}

func TestRunAnswersSectionsAndPages(t *testing.T) {
	f := newFake(t)
	f.jobs = []job{
		{ID: "s1", Op: "section", Payload: json.RawMessage(`{"title_id":7}`)},
		{ID: "s2", Op: "section", Payload: json.RawMessage(`{"title_id":8}`)},
		{ID: "p1", Op: "file", Payload: json.RawMessage(`{"path":"why.html"}`)},
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := newApp(newHolyArrs(f.srv.URL, "hap_test"), config{WaitingOnly: true}, log.New(io.Discard, "", 0))
	done := make(chan struct{})
	go func() { a.run(ctx); close(done) }()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, a1 := f.answer("s1")
		_, a2 := f.answer("s2")
		_, a3 := f.answer("p1")
		if a1 && a2 && a3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done

	raw, ok := f.answer("s1")
	if !ok {
		t.Fatal("no section answer")
	}
	var c card
	if err := json.Unmarshal(raw, &c); err != nil || len(c.Rows) == 0 || !strings.Contains(c.Rows[0].Text, "200 releases") {
		t.Fatalf("section: %s", raw)
	}
	checkCard(t, c)
	if raw, _ := f.answer("s2"); string(raw) != "null" {
		t.Fatalf("title not in Library: want null, got %s", raw)
	}
	raw, _ = f.answer("p1")
	var fa fileAnswer
	if json.Unmarshal(raw, &fa); fa.Status != 200 || !bytes.Contains(fa.Body, []byte(`"recent":[`)) {
		t.Fatalf("page: %d", fa.Status)
	}
	if !bytes.Contains(f.pages, []byte(`"why.html"`)) {
		t.Fatalf("pages declared: %s", f.pages)
	}
}
