package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func ptr64(n int64) *int64 { return &n }

func refusedRel(job int64, code, text string, pts int) release {
	return release{JobID: ptr64(job), Name: fmt.Sprintf("Rel.%s.%d", code, pts), Outcome: "refused", Points: pts,
		Reasons: []reason{{Code: "match.title", Effect: "pass", Text: "title matches"}, {Code: code, Effect: "fail", Text: text}}}
}

func TestSummarize(t *testing.T) {
	var rels []release
	for i := 0; i < 112; i++ {
		rels = append(rels, refusedRel(7, "hard.language", "German audio; wants English", i))
	}
	for i := 0; i < 41; i++ {
		rels = append(rels, refusedRel(7, "hard.size", "too small", 0))
	}
	rels = append(rels, release{JobID: ptr64(7), State: "turned_down", Reasons: []reason{{Code: "turned_down.reason", Effect: "fail", Text: "turned down: fake"}}})
	// Two failing rules: never the closest miss, and the first one decides.
	rels = append(rels, release{JobID: ptr64(7), Outcome: "refused", Points: 999, Reasons: []reason{{Code: "hard.size", Effect: "fail"}, {Code: "hard.seeders", Effect: "fail"}}})
	s := summarize(7, time.Now(), rels, true)
	if s.Total != 155 || s.Passed != 0 || !s.RulesChanged {
		t.Fatalf("summary: %+v", s)
	}
	if s.Groups[0].Code != "hard.language" || s.Groups[0].N != 112 || len(s.Groups[0].Rels) != snapRels || s.Groups[0].Example != "German audio; wants English" {
		t.Fatalf("first group: %+v", s.Groups[0])
	}
	if s.Groups[1].Code != "hard.size" || s.Groups[1].N != 42 || s.Groups[2].Code != "hard.turned_down" {
		t.Fatalf("groups: %+v", s.Groups)
	}
	if s.Closest == nil || s.Closest.Points != 111 || len(s.Closest.Fails) != 1 {
		t.Fatalf("closest: %+v", s.Closest)
	}
	// Something passed: no closest miss.
	rels = append(rels, release{JobID: ptr64(7), Outcome: "chosen"})
	if s := summarize(7, time.Now(), rels, false); s.Passed != 1 || s.Closest != nil {
		t.Fatalf("passed: %+v", s)
	}
}

func TestSnapStoreKeepsNewestAndPersists(t *testing.T) {
	dir := t.TempDir()
	st := newSnapStore(dir)
	now := time.Now()
	for i := int64(1); i <= snapKeep+20; i++ {
		st.add(snapshot{JobID: i, At: now})
	}
	st.add(snapshot{JobID: 9999, At: now.Add(-15 * 24 * time.Hour)}) // older than HolyArrs keeps
	all := st.all()
	if len(all) != snapKeep || all["1"].JobID != 0 || all[fmt.Sprint(snapKeep+20)].JobID == 0 || all["9999"].JobID != 0 {
		t.Fatalf("kept %d", len(all))
	}
	if err := st.save(); err != nil {
		t.Fatal(err)
	}
	back := newSnapStore(dir)
	if len(back.all()) != snapKeep {
		t.Fatalf("read back %d", len(back.all()))
	}
}

func TestReadNewSearchesSavesOncePerSearch(t *testing.T) {
	reads := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/searches", func(w http.ResponseWriter, r *http.Request) {
		end := time.Now()
		json.NewEncoder(w).Encode(map[string]any{"recent": []map[string]any{
			{"job_id": 7, "state": "done", "title_id": 3, "found": 2, "outcome": "none", "ended_at": end},
			{"job_id": 6, "state": "done", "title_id": 3, "found": 5, "outcome": "none", "ended_at": end}, // no longer listed by HolyArrs
			{"job_id": 5, "state": "done", "title_id": 3, "found": 0, "outcome": "none"},                  // nothing to explain
			{"job_id": 4, "state": "failed", "title_id": 3, "found": 0, "outcome": "failed"},
		}})
	})
	mux.HandleFunc("GET /api/v1/titles/3/releases", func(w http.ResponseWriter, r *http.Request) {
		reads++
		json.NewEncoder(w).Encode(releasesPage{Total: 2, Releases: []release{
			refusedRel(7, "hard.language", "x", 1), refusedRel(7, "hard.size", "y", 2),
		}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	a := &app{ha: newHolyArrs(srv.URL, "hap_test"), log: log.New(io.Discard, "", 0), snaps: newSnapStore(t.TempDir())}
	ctx := context.Background()
	if err := a.readNewSearches(ctx); err != nil {
		t.Fatal(err)
	}
	all := a.snaps.all()
	if len(all) != 1 || all["7"].Total != 2 {
		t.Fatalf("saved: %+v", all)
	}
	if reads != 1 {
		t.Fatalf("one read per title, got %d", reads)
	}
	// Next round: 7 is saved and 6 was tried, so nothing is read again.
	if err := a.readNewSearches(ctx); err != nil || reads != 1 {
		t.Fatalf("second round: %v, reads %d", err, reads)
	}
}
