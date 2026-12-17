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

// Serve the controls inline so a page still needs just one sandboxed file request.
var pageTemplate = bytes.Replace(activityHTML, []byte("/*DECISIONS*/"), decisionJS, 1)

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
func serveFile(j job, cfg config) fileAnswer {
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
	return fileAnswer{Status: http.StatusOK, Type: "text/html; charset=utf-8", Body: pageHTML(cfg)}
}

func pageHTML(cfg config) []byte {
	s, _ := json.Marshal(cfg) // only numbers and booleans: safe inside <script>
	return bytes.Replace(pageTemplate, settingsMark, s, 1)
}
