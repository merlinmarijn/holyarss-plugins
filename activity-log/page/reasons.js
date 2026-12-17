// ---- Why: a Recent line with a reason opens downwards to show it ----
// Searches read the verdict HolyArrs stored for every release they found;
// events show the reason HolyArrs wrote down with them. Nothing is changed.
var REASONS = /*LABELS*/null || { labels: {}, step_labels: {} };
var SNAPS = /*SNAPSHOTS*/null || {};
var PAGE_OPENED = Date.now();
var whyOpen = {}, releaseCache = {};

function reasonLabel(code) {
  if (REASONS.labels[code]) return REASONS.labels[code];
  return REASONS.step_labels[code.split(".")[0]] || { name: code, why: "stopped on " + code };
}
// says(112, "were in the wrong language") reads "112 were in the wrong language"; for 1, "was".
function says(n, why) {
  if (n === 1) {
    var turns = [["were ", "was "], ["are ", "is "], ["need ", "needs "], ["hold ", "holds "]];
    for (var i = 0; i < turns.length; i++) if (why.indexOf(turns[i][0]) === 0) { why = turns[i][1] + why.slice(turns[i][0].length); break; }
  }
  return n + " " + why;
}
// The one reason that decided a release: its first failing rule, or how it came out.
function verdictOf(r) {
  var rs = r.reasons || [], i;
  if (r.state === "turned_down") {
    for (i = 0; i < rs.length; i++) if (rs[i].code === "turned_down.reason") return { code: "hard.turned_down", why: rs[i] };
    return { code: "hard.turned_down", why: null };
  }
  for (i = 0; i < rs.length; i++) {
    if (rs[i].effect === "fail") return { code: rs[i].code === "turned_down.reason" ? "hard.turned_down" : rs[i].code, why: rs[i] };
  }
  if (r.outcome === "chosen" || r.outcome === "held" || r.outcome === "passed_over") return { code: "outcome." + r.outcome, why: null };
  return { code: "outcome.refused", why: null };
}
function failCount(r) { return (r.reasons || []).filter(function (x) { return x.effect === "fail"; }).length; }
function reasonColour(code) {
  if (code === "outcome.chosen") return cvar("import");
  if (code === "outcome.held") return cvar("waiting");
  if (code.indexOf("outcome.") === 0 || code.indexOf("rank.") === 0) return cvar("search");
  if (code.indexOf("match.") === 0) return cvar("background");
  return cvar("failed");
}
function bytes(b) {
  if (!b) return "";
  var u = ["B", "KB", "MB", "GB", "TB"], i = 0;
  while (b >= 1000 && i < u.length - 1) { b /= 1000; i++; }
  return (b >= 100 || i === 0 ? Math.round(b) : b.toFixed(1)) + " " + u[i];
}
function baseName(p) { return String(p || "").split("/").pop(); }
// "a; b; c" written by HolyArrs as one line reads better as a list.
function parts(text) {
  return String(text || "").split(/;\s+/).map(function (x) { return x.trim(); }).filter(Boolean);
}
function list(items, cls) {
  var ul = el("ul", cls || "why-list");
  items.forEach(function (t) { ul.appendChild(typeof t === "string" ? el("li", null, t) : t); });
  return ul;
}
function head(text) { return el("h4", null, text); }

// hasWhy says whether a Recent line has more to say when opened.
function hasWhy(x) {
  var s = x.search;
  if (s) {
    if (s.outcome === "failed") return !!s.error;
    return !!s.title_id && (s.outcome === "none" || s.outcome === "chosen" || s.outcome === "held" || s.outcome === "shown");
  }
  var d = x.event && x.event.Data;
  if (!d) return false;
  return !!(d.reason || d.release || (d.result && d.result.length) || (d.paths && d.paths.length) || (d.sources && d.sources.length));
}

function toggleWhy(x, r) {
  if (whyOpen[x.key]) {
    delete whyOpen[x.key];
    r.el.classList.remove("open"); r.el.setAttribute("aria-expanded", "false");
    if (r.panel) r.panel.remove();
    r.panel = null;
    return;
  }
  whyOpen[x.key] = true;
  r.el.classList.add("open"); r.el.setAttribute("aria-expanded", "true");
  var p = r.panel = el("div", "why");
  p.addEventListener("click", function (e) { e.stopPropagation(); });
  p.addEventListener("keydown", function (e) { e.stopPropagation(); });
  var wait = el("div", "why-wait"); wait.appendChild(el("span", "spin")); wait.appendChild(document.createTextNode("Reading what happened…"));
  p.appendChild(wait);
  r.el.appendChild(p);
  (x.search ? searchWhy(x.search) : Promise.resolve(eventWhy(x.event))).then(function (node) {
    if (whyOpen[x.key] && r.panel === p) p.replaceChildren(node);
  });
}

// ---- events: the reason HolyArrs wrote down ----
var SOURCE_WHY = { down: "not reachable", rate_limited: "slowed down", paused: "paused", failed: "failed" };
function eventWhy(e) {
  var d = e.Data || {}, out = el("div");
  if (d.reason) {
    var ps = parts(d.reason);
    out.appendChild(head("Why"));
    if (ps.length > 1) out.appendChild(list(ps)); else out.appendChild(el("p", null, cap(d.reason) + "."));
  }
  var files = (d.result && d.result.length ? d.result.map(function (f) {
    return { name: baseName(f.source_file), outcome: f.outcome, error: f.error };
  }) : (d.paths || []).map(function (f) { return { name: baseName(f.from), outcome: f.method, error: "" }; }));
  if (files.length) {
    out.appendChild(head(files.length === 1 ? "The file" : "The files"));
    out.appendChild(list(files.map(function (f) {
      var li = el("li");
      li.appendChild(el("span", "why-file", f.name));
      var word = { refused: "not imported", refuse: "not imported", skip: "skipped", placed: "imported", copy: "imported", hardlink: "imported", move: "imported" }[f.outcome] || f.outcome;
      if (word) li.appendChild(el("span", "why-tag", word));
      if (f.error) li.appendChild(list(parts(f.error), "why-list sub"));
      return li;
    })));
  }
  if (d.sources && d.sources.length) {
    out.appendChild(head("Sources"));
    out.appendChild(list(d.sources.map(function (s) { return s.name + ": " + (SOURCE_WHY[s.why] || s.why || "no answer"); })));
  }
  var facts = [];
  if (d.release) facts.push(["Release", d.release]);
  if (d.downloader) facts.push(["Downloader", d.downloader + (d.progress != null ? " · " + pct(d.progress) + " done" : "")]);
  if (d.save_path) facts.push(["Folder", d.save_path]);
  if (facts.length) {
    var dl = el("dl", "why-facts");
    facts.forEach(function (f) { dl.appendChild(el("dt", null, f[0])); dl.appendChild(el("dd", null, f[1])); });
    out.appendChild(dl);
  }
  if (!out.childNodes.length) out.appendChild(el("p", "muted", e.Summary || "HolyArrs gave no more detail."));
  return out;
}
function cap(s) { s = String(s || ""); return s.charAt(0).toUpperCase() + s.slice(1).replace(/\.$/, ""); }

// ---- searches: what happened to every release it found ----
async function releasesOf(titleId) {
  var c = releaseCache[titleId];
  if (c && Date.now() - c.at < 30000) return c.data;
  var all = null;
  for (var p = 0; p < 4; p++) {
    var r = await call("/api/v1/titles/" + titleId + "/releases?limit=500&offset=" + (p * 500));
    if (r.status !== 200 || !r.body) return { error: r.status };
    if (!all) all = r.body; else all.releases = all.releases.concat(r.body.releases || []);
    if ((r.body.releases || []).length < 500 || all.releases.length >= r.body.total) break;
  }
  all.releases = all.releases || [];
  releaseCache[titleId] = { at: Date.now(), data: all };
  return all;
}

// A search's summary, from HolyArrs' live list or from the copy Live
// Activity saved when the search finished: the same shape either way.
function relOf(r) {
  return { name: r.name, source: r.source_name, size: r.size, seeders: r.seeders, points: r.points,
    fails: (r.reasons || []).filter(function (x) { return x.effect === "fail"; }).map(function (x) { return x.text; }) };
}
function liveSummary(rels, rulesChanged) {
  var groups = {}, order = [], passed = 0, close = null;
  rels.forEach(function (r) {
    var v = verdictOf(r);
    if (r.outcome === "chosen") passed++;
    var g = groups[v.code];
    if (!g) { g = groups[v.code] = { code: v.code, n: 0, example: v.why ? v.why.text : "", rels: [] }; order.push(g); }
    g.n++; g.rels.push(relOf(r));
    if (v.code.indexOf("outcome.") !== 0 && failCount(r) === 1 && (!close || (r.points || 0) > (close.points || 0))) close = r;
  });
  order.sort(function (a, b) { return b.n - a.n || (a.code < b.code ? -1 : 1); });
  return { total: rels.length, passed: passed, rules_changed: rulesChanged, groups: order, closest: close && !passed ? relOf(close) : null, saved: false };
}

async function searchWhy(s) {
  var out = el("div");
  if (s.outcome === "failed") {
    var msg = String(s.error || ""), i = msg.indexOf(": ");
    var lead = i > 0 ? msg.slice(0, i) : msg, rest = i > 0 ? parts(msg.slice(i + 2)) : [];
    out.appendChild(head("Why"));
    out.appendChild(el("p", null, cap(lead) + "."));
    if (rest.length) out.appendChild(list(rest));
    out.appendChild(el("p", "why-todo", "Check your Sources in Settings > Sources. HolyArrs searches again on its own."));
    return out;
  }
  var sum = null, data = await releasesOf(s.title_id);
  if (!data.error) {
    var rels = data.releases.filter(function (r) { return r.job_id === s.job_id; });
    if (rels.length) sum = liveSummary(rels, data.rules_changed);
  }
  if (!sum && SNAPS[s.job_id]) { sum = SNAPS[s.job_id]; sum.saved = true; }
  if (!sum) {
    if (data.error === 401 || data.error === 403) {
      out.appendChild(el("p", "muted", "You need the right to manage the Library to see the releases."));
    } else if (data.error) {
      out.appendChild(el("p", "muted", "HolyArrs did not send the releases (" + data.error + "). Close and open this again in a moment."));
    } else if (!s.found) {
      out.appendChild(el("p", null, "No Source had a release for this."));
      out.appendChild(list(["It may not be out yet on the sites your Sources search.", "Check that your Sources answer in Settings > Sources.", "HolyArrs searches again on its own."], "why-list todo"));
    } else if (Date.parse(s.ended_at || 0) > PAGE_OPENED - 60000) {
      out.appendChild(el("p", "muted", "Live Activity saves the reasons when a search finishes. Open Live Activity again to load the reasons for this one."));
    } else {
      out.appendChild(el("p", "muted", "This search ran before Live Activity started saving reasons, and HolyArrs now only lists a newer search for this title. Searches from now on keep their reasons."));
    }
    return out;
  }

  if (sum.rules_changed) out.appendChild(el("p", "why-note", "Your pick rules changed after this search, so these are the old rules' reasons. Search again to see what the new rules say."));
  out.appendChild(head("What happened to the " + plural(sum.total, "release", "releases")));
  sum.groups.forEach(function (g) { out.appendChild(reasonRow(g, sum.total)); });

  if (sum.closest && !sum.passed) {
    var c = sum.closest, code = null;
    // Name the rule from the group the closest miss is in.
    sum.groups.forEach(function (g) { if (!code && g.rels.some(function (r) { return r.name === c.name; })) code = g.code; });
    out.appendChild(head("Closest miss"));
    var box = el("div", "why-close");
    var why = code ? says(1, reasonLabel(code).why).slice(2) : "broke one rule";
    box.appendChild(el("p", null, "Only one rule stopped this one: it " + why + (c.fails && c.fails[0] ? " (" + c.fails[0] + ")" : "") + "."));
    box.appendChild(releaseLine(c));
    out.appendChild(box);
  }

  var top = sum.groups[0], l = top && reasonLabel(top.code);
  if (top && !sum.passed && top.code.indexOf("outcome.") !== 0) {
    var share = top.n / sum.total;
    var t = (share >= 0.9 ? "Almost all of them " : share >= 0.5 ? "Most of them " : "The largest group ") + says(2, l.why).slice(2) + ".";
    if (l.fix) t += " If you would accept such releases, change it in " + l.fix + ".";
    out.appendChild(el("p", "why-todo", t));
  }
  if (sum.saved) out.appendChild(el("p", "why-saved", "Saved by Live Activity when the search finished; HolyArrs now lists a newer search for this title."));
  return out;
}

function reasonRow(g, total) {
  var l = reasonLabel(g.code), n = g.n;
  var row = el("div", "why-reason"); row.style.setProperty("--rc", reasonColour(g.code));
  var b = el("button"); b.type = "button"; b.setAttribute("aria-expanded", "false");
  b.appendChild(el("b", null, says(n, l.why)));
  var more = el("span", "why-more", "Show " + (n === 1 ? "it" : "them"));
  b.appendChild(more);
  row.appendChild(b);
  var m = el("div", "why-meter"), i = el("i"); i.style.width = Math.max(2, Math.round(n / total * 100)) + "%"; m.appendChild(i); row.appendChild(m);
  if (g.example || l.fix) {
    var d = el("div", "why-detail", g.example || "");
    if (l.fix) d.appendChild(el("span", "why-fix", (g.example ? " · " : "") + "Change this in " + l.fix));
    row.appendChild(d);
  }
  var box = null;
  b.addEventListener("click", function () {
    if (box) { box.remove(); box = null; more.textContent = "Show " + (n === 1 ? "it" : "them"); b.setAttribute("aria-expanded", "false"); return; }
    box = el("div", "why-rels"); var shown = 0, have = g.rels.length;
    var btn = el("button", "why-showmore"); btn.type = "button";
    function add() {
      g.rels.slice(shown, shown + 20).forEach(function (r) { box.insertBefore(releaseLine(r), btn); });
      shown += 20; btn.hidden = shown >= have; btn.textContent = "Show " + Math.min(20, have - shown) + " more";
    }
    btn.addEventListener("click", add); box.appendChild(btn); add();
    if (have < n) box.appendChild(el("p", "why-saved", "Showing " + have + " of " + n + ": Live Activity saves a few examples of each reason."));
    row.appendChild(box); more.textContent = "Hide"; b.setAttribute("aria-expanded", "true");
  });
  return row;
}

function releaseLine(r) {
  var row = el("div", "why-rel");
  row.appendChild(el("div", "why-name", r.name));
  var m = el("div", "why-meta");
  [r.source, bytes(r.size), r.seeders != null ? plural(r.seeders, "seeder", "seeders") : "", r.points ? r.points + " points" : ""]
    .filter(Boolean).forEach(function (x) { m.appendChild(el("span", null, x)); });
  (r.fails || []).forEach(function (x) { m.appendChild(el("span", "bad", "✕ " + x)); });
  row.appendChild(m);
  return row;
}
