package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoadConfigDefaultsAndClamps(t *testing.T) {
	c := loadConfig(func(string) string { return "" })
	if c != (config{RefreshSec: 5, ShowDownloads: true, RecentCount: 40}) {
		t.Fatalf("defaults: %+v", c)
	}
	env := map[string]string{
		envSetting + "REFRESH":         "1",
		envSetting + "RECENT_COUNT":    "5000",
		envSetting + "SHOW_BACKGROUND": "true",
		envSetting + "SHOW_DOWNLOADS":  "false",
	}
	c = loadConfig(func(k string) string { return env[k] })
	if c.RefreshSec != 2 || c.RecentCount != 200 || !c.ShowBackground || c.ShowDownloads {
		t.Fatalf("clamped: %+v", c)
	}
}

func TestServeFile(t *testing.T) {
	cfg := config{RefreshSec: 7, ShowDownloads: true, RecentCount: 40}
	ans := serveFile(job{ID: "1", Op: "file", Payload: json.RawMessage(`{"path":"activity.html"}`)}, cfg, map[string]snapshot{"42": {JobID: 42, Total: 3}})
	if ans.Status != 200 || !strings.HasPrefix(ans.Type, "text/html") {
		t.Fatalf("page: %d %q", ans.Status, ans.Type)
	}
	if bytes.Contains(ans.Body, settingsMark) || !bytes.Contains(ans.Body, []byte(`"refresh_sec":7`)) {
		t.Fatal("settings were not put into the page")
	}
	if bytes.Contains(ans.Body, []byte("/*DECISIONS*/")) || !bytes.Contains(ans.Body, decisionJS) {
		t.Fatal("decision actions missing from served page")
	}
	if bytes.Contains(ans.Body, []byte("/*REASONS*/")) || !bytes.Contains(ans.Body, []byte("function toggleWhy")) {
		t.Fatal("reasons missing from served page")
	}
	if bytes.Contains(ans.Body, snapsMark) || !bytes.Contains(ans.Body, []byte(`{"42":{"job_id":42`)) {
		t.Fatal("saved search reasons missing from served page")
	}
	if bytes.Contains(ans.Body, labelsMark) || !bytes.Contains(ans.Body, []byte(`"hard.language":{"name":"Wrong language"`)) {
		t.Fatal("reason words missing from served page")
	}
	for _, p := range []string{"other.html", "../activity.html", ""} {
		raw, _ := json.Marshal(map[string]string{"path": p})
		if a := serveFile(job{ID: "2", Op: "file", Payload: raw}, cfg, nil); a.Status != 404 {
			t.Fatalf("%q: want 404, got %d", p, a.Status)
		}
	}
	if a := serveFile(job{ID: "3", Op: "other"}, cfg, nil); a.Status != 404 {
		t.Fatalf("unknown op: %d", a.Status)
	}
}

func TestReasonWords(t *testing.T) {
	for code, l := range labels {
		if l.Name == "" || l.Why == "" {
			t.Errorf("%s: name or why missing", code)
		}
	}
	if bytes.Count(reasonsJS, labelsMark) != 1 || bytes.Count(activityHTML, []byte("/*REASONS*/")) != 1 {
		t.Fatal("reason marks must be in the page once")
	}
}

func TestPageMarkPresentOnce(t *testing.T) {
	if n := bytes.Count(activityHTML, settingsMark); n != 1 {
		t.Fatalf("settings mark found %d times", n)
	}
}

// TestRunAgainstFakeHolyArrs declares the page, answers one file request and
// stops cleanly when the context ends.
func TestRunAgainstFakeHolyArrs(t *testing.T) {
	var mu sync.Mutex
	var declared []map[string]any
	var answered map[string]any
	served := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPut && r.URL.Path == pagesHook:
			_ = json.NewDecoder(r.Body).Decode(&declared)
			w.WriteHeader(204)
		case r.Method == http.MethodGet && r.URL.Path == pagesHook:
			if served {
				w.WriteHeader(204)
				return
			}
			served = true
			_, _ = io.WriteString(w, `{"id":"j1","op":"file","payload":{"path":"activity.html"}}`)
		case r.Method == http.MethodPost && r.URL.Path == pagesHook:
			_ = json.NewDecoder(r.Body).Decode(&answered)
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	a := &app{ha: newHolyArrs(srv.URL, "tok"), cfg: loadConfig(func(string) string { return "" }), log: log.New(io.Discard, "", 0)}
	done := make(chan struct{})
	go func() { a.run(ctx); close(done) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		ok := declared != nil && answered != nil
		mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("page was not declared and served in time")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop after the context ended")
	}

	if len(declared) != 1 || declared[0]["id"] != "activity" || declared[0]["file"] != "activity.html" ||
		!reflect.DeepEqual(declared[0]["sidebar"], map[string]any{"section": "activity", "weight": float64(0)}) {
		t.Fatalf("declared: %v", declared)
	}
	if answered["job"] != "j1" {
		t.Fatalf("answer: %v", answered)
	}
	data, _ := answered["data"].(map[string]any)
	if data["status"] != float64(200) || data["body"] == "" {
		t.Fatalf("answer data: %v", data)
	}
}

func TestDeclarePagesOnOlderHolyArrs(t *testing.T) {
	requests := make(chan []map[string]any, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var pages []map[string]any
		if err := json.NewDecoder(r.Body).Decode(&pages); err != nil || len(pages) != 1 {
			t.Errorf("invalid declaration: %v, %v", pages, err)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		select {
		case requests <- pages:
		default:
			t.Error("unexpected extra declaration")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if _, ok := pages[0]["sidebar"]; ok {
			http.Error(w, `not valid: json: unknown field "sidebar"`, http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a := &app{ha: newHolyArrs(srv.URL, "tok"), log: log.New(io.Discard, "", 0)}
	a.declarePages(ctx)
	if len(requests) != 2 || ctx.Err() != nil {
		t.Fatalf("expected two declarations, got %d (context: %v)", len(requests), ctx.Err())
	}
	first, fallback := <-requests, <-requests
	delete(first[0], "sidebar")
	if !reflect.DeepEqual(first, fallback) {
		t.Fatalf("fallback changed other page fields: %v", fallback)
	}
}
