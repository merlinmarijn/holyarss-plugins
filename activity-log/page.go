package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/http"
)

//go:embed page/activity.html
var activityHTML []byte

//go:embed page/decisions.js
var decisionJS []byte

//go:embed page/reasons.js
var reasonsJS []byte

// Serve the scripts inline so a page still needs just one sandboxed file
// request. The reason words go in once: they never change while running.
var pageTemplate = func() []byte {
	b := bytes.Replace(activityHTML, []byte("/*DECISIONS*/"), decisionJS, 1)
	b = bytes.Replace(b, []byte("/*REASONS*/"), reasonsJS, 1)
	var words bytes.Buffer
	enc := json.NewEncoder(&words)
	enc.SetEscapeHTML(true) // "<" and ">" as \u003c: safe inside <script>
	_ = enc.Encode(reasons)
	return bytes.Replace(b, labelsMark, bytes.TrimSpace(words.Bytes()), 1)
}()

// labelsMark is where the reason words go.
var labelsMark = []byte("/*LABELS*/null")

// settingsMark is replaced with the owner's settings each time the page is served.
var settingsMark = []byte("/*SETTINGS*/null")

// fileAnswer is what HolyArrs expects back for a page file. Body goes out as
// base64, which is how Go writes a []byte in JSON.
type fileAnswer struct {
	Status int    `json:"status"`
	Type   string `json:"type,omitempty"`
	Body   []byte `json:"body,omitempty"`
}

// serveFile answers one page file request. The page is a single file.
func serveFile(j job, cfg config, snaps map[string]snapshot) fileAnswer {
	if j.Op != "file" {
		return fileAnswer{Status: http.StatusNotFound}
	}
	var in struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(j.Payload, &in) != nil {
		return fileAnswer{Status: http.StatusBadRequest}
	}
	if in.Path != "activity.html" {
		return fileAnswer{Status: http.StatusNotFound}
	}
	return fileAnswer{Status: http.StatusOK, Type: "text/html; charset=utf-8", Body: pageHTML(cfg, snaps)}
}

// snapsMark is where the saved search summaries go.
var snapsMark = []byte("/*SNAPSHOTS*/null")

func pageHTML(cfg config, snaps map[string]snapshot) []byte {
	s, _ := json.Marshal(cfg) // only numbers and booleans: safe inside <script>
	b := bytes.Replace(pageTemplate, settingsMark, s, 1)
	if snaps == nil {
		snaps = map[string]snapshot{}
	}
	var sn bytes.Buffer
	enc := json.NewEncoder(&sn)
	enc.SetEscapeHTML(true) // release names may hold "<": keep them inside <script>
	_ = enc.Encode(snaps)
	return bytes.Replace(b, snapsMark, bytes.TrimSpace(sn.Bytes()), 1)
}
