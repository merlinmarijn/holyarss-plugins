// Load decisions only when asked. HolyArrs inspects the download folder for this call.
var resolveBox = $("resolve"), review = null, refreshAfterAction = false, noticeTimer;
var decisionPath = "/api/v1/needs-decision";

function shortReason(reason) {
  if (/inspected audio does not establish/i.test(reason)) return "Could not verify the required audio languages";
  if (/no file in the download matched/i.test(reason)) return "No matching file found";
  if (/^edition (is|does)|disagree about the edition/i.test(reason)) return "Check the movie edition";
  return reason || "Needs your decision before it is imported";
}
function decisionLabel(d) {
  var ep = d.episode || {};
  return [ep.label || (ep.episode != null ? "S" + ep.season + "E" + ep.episode : ""), ep.name, d.version].filter(Boolean).join(" · ") || d.title;
}
function actionButton(label, fn, cls) {
  var b = el("button", cls, label);
  b.type = "button";
  b.onclick = fn;
  return b;
}
function messageFor(r) {
  if (!r.status) return "HolyArrs did not respond. Check the current status before trying again.";
  if (r.status === 403) return "Access denied. Check your account and the permissions for Live Activity in Add-ons.";
  return r.body && (r.body.error || r.body.message) || "HolyArrs returned " + r.status + ".";
}
function refreshActivity() {
  clearTimeout(timer);
  if (busy) refreshAfterAction = true;
  else check();
}
function dismissReview() {
  if (!review || review.saving) return;
  var trigger = review.trigger;
  review = null;
  trigger.setAttribute("aria-expanded", "false");
  resolveBox.close();
  trigger.focus({ preventScroll: true });
}
resolveBox.oncancel = function (e) { e.preventDefault(); dismissReview(); };
resolveBox.onclick = function (e) {
  if (e.target !== resolveBox) return;
  var r = resolveBox.getBoundingClientRect();
  if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) dismissReview();
};
function placeDropdown() {
  if (!review || !resolveBox.classList.contains("dropdown")) return;
  var a = review.trigger.getBoundingClientRect(), box = resolveBox;
  if (!review.trigger.isConnected || a.bottom < 0 || a.top > innerHeight) return dismissReview();
  box.style.left = Math.max(12, Math.min(innerWidth - box.offsetWidth - 12, a.right - box.offsetWidth)) + "px";
  var below = innerHeight - a.bottom - 20, above = a.top - 20;
  var flip = below < box.scrollHeight && above > below;
  box.style.maxHeight = Math.min(innerHeight - 24, Math.max(210, flip ? above : below)) + "px";
  box.style.top = Math.max(12, Math.min(innerHeight - box.offsetHeight - 12, flip ? a.top - box.offsetHeight - 6 : a.bottom + 6)) + "px";
}
window.addEventListener("resize", placeDropdown);
window.addEventListener("scroll", placeDropdown);
function panel(title, explanation, dropdown) {
  resolveBox.classList.toggle("dropdown", !!dropdown);
  resolveBox.removeAttribute("style");
  var header = el("div", "intro"), h = el("h2", "", title);
  h.id = "resolveTitle"; h.tabIndex = -1;
  header.appendChild(h);
  if (explanation) header.appendChild(el("p", "", explanation));
  resolveBox.replaceChildren(header);
  if (!resolveBox.open) resolveBox.showModal();
  resolveBox.scrollTop = 0;
  h.focus({ preventScroll: true });
  placeDropdown();
}
function problem(text) {
  var p = el("p", "error", text);
  p.setAttribute("role", "alert");
  resolveBox.appendChild(p);
  p.scrollIntoView({ block: "nearest" });
}
function footer(label, submit) {
  var f = el("div", "footer");
  f.appendChild(actionButton("Cancel", dismissReview));
  if (submit) f.appendChild(actionButton(label, submit, "primary"));
  resolveBox.appendChild(f);
}
function choice(label, symbol, fn, danger) {
  var b = actionButton(label, fn, "choice" + (danger ? " danger" : ""));
  b.prepend(icon(symbol));
  resolveBox.appendChild(b);
}
function validID(n) { return Number.isSafeInteger(n) && n > 0; }
// HolyArrs 1.4.2 reports the highest download ID for a decision, even when
// an earlier grab finished last. Only an exact pending slot can bridge that gap.
function matchDecisions(row, decisions) {
  var pending = new Set((row.episodes || []).filter(ep => ep.state === "needs_a_decision").map(ep => ep.slot_id));
  var result = [];
  for (var d of decisions) {
    if (!validID(d.slot_id)) continue;
    if (d.download_id === row.id) {
      result.push(d);
      continue;
    }
    if (!pending.has(d.slot_id) || !validID(row.title_id) || row.title_id !== d.title_id ||
        !["show","artist"].includes(row.kind) || row.kind !== d.kind || !validID(d.download_id)) continue;
    // Never use a different grab's files or pack, or scan a shared save path.
    result.push({ ...d, otherDownload: true, import_folder: row.import_folder,
      import_file: undefined, pack_slot_ids: [], in_the_way: false, incoming: undefined, retry_at: undefined });
  }
  return result;
}
async function readDecisions(row) {
  var r = await call(decisionPath);
  if (r.status !== 200 || !Array.isArray(r.body?.items)) throw Error(messageFor(r));
  return matchDecisions(row, r.body.items);
}
async function openDecision(trigger, key) {
  var it = items.find(function (x) { return x.key === key && x.type === "decision"; });
  if (review || !it || !validID(it.download.id)) return;
  var ctx = review = { trigger: trigger, item: it, id: it.download.id, saving: false };
  trigger.setAttribute("aria-expanded", "true");
  panel("Checking download...", it.what, true);
  try {
    var rows = await readDecisions(it.download);
    if (review !== ctx) return;
    if (!rows.length) {
      panel("No matching decision", "This download may have changed. Refresh or check HolyArrs for details.", true);
      choice("Refresh", "again", function () { dismissReview(); refreshActivity(); });
      choice("Open decisions in HolyArrs", "open", function () { openHost("/downloads/decide"); });
      placeDropdown();
      return;
    }
    ctx.rows = rows.sort(function (a,b) { return decisionLabel(a).localeCompare(decisionLabel(b), "en", {numeric:true}); });
    showChoices(ctx);
  } catch (e) {
    if (review !== ctx) return;
    panel("Cannot load decisions", e.message, true);
    choice("Close", "failed", dismissReview);
    placeDropdown();
  }
}
async function openHost(path) {
  var ctx = review, r = await bridge({ open: path });
  if (ctx !== review) return;
  if (r.status === 200) dismissReview();
  else problem("Could not open this page. Open " + path + " in HolyArrs.");
}
function showChoices(ctx) {
  var d = ctx.rows[0], row = ctx.item.download;
  panel(ctx.item.what, shortReason(d.reason || row.refused_why), true);
  if (ctx.rows.length > 1) resolveBox.firstChild.appendChild(el("p", "", ctx.rows.length + " decisions in this download"));
  function offer(label, symbol, kind, danger) {
    choice(label, symbol, function () { reviewAction(ctx, kind, label); }, danger);
  }
  offer("Review details", "info", "details");
  var some = function (test) { return ctx.rows.some(test); };
  var split = some(x => x.otherDownload);
  if (split) resolveBox.firstChild.appendChild(el("p", "", "HolyArrs linked another release to this item. Check the release before rejecting it."));
  if (!some(x => x.reading)) {
    if (some(x => x.in_the_way)) {
      offer("Keep existing file", "library", "keep_in_the_way");
      offer("Replace existing file", "upgrade", "replace_in_the_way");
    }
    if (some(x => x.kind === "movie" && /^(edition (is|does)\b|file and release name disagree about the edition)/i.test(x.reason)))
      offer("Set edition", "added", "edition");
    if (some(x => x.kind === "movie" && x.import_file)) offer("Import this file", "import", "import");
    if (some(x => x.import_folder)) offer("Match a file by hand", "library", "manual");
    if (some(x => x.otherDownload && !x.import_folder))
      choice("Match a file in HolyArrs", "open", function () { openHost("/library/import-files"); });
    if (row.can_import || some(x => /HOLYARRS_SAVE_PATH|where the Downloader says it is|^HolyArrs may not (read the downloaded file|write to the folder)|^The file could not be placed: something went wrong|^Reading the download folder took too long|^No file in the download matched/i.test(x.reason)))
      offer("Retry import", "again", "again");
    offer("Search again", "search", "search");
    if (some(x => allowedFor(x, "turn_down"))) offer(split ? "Reject linked release and search" : "Reject release and search", "failed", "turn_down");
    offer("Stop looking", "stop", "stop", true);
  } else {
    resolveBox.appendChild(el("p", "", "HolyArrs is reading these files. Check again shortly."));
  }
  if (validID(d.title_id)) choice("Open title in HolyArrs", "open", function () { openHost("/library/" + d.title_id); });
  placeDropdown();
  if (review === ctx) resolveBox.querySelector("button").focus({preventScroll:true});
}
var explain = {
  search: "Search for a suitable release again. HolyArrs may download a match.",
  turn_down: "Reject this release and look for another. HolyArrs may download a new match.",
  stop: "Turn off automatic searches for this selection. This does not delete files.",
  import: "Confirm this video belongs to the selected movie.",
  replace_in_the_way: "Move the existing file to Recently deleted and import the downloaded file in its place.",
  keep_in_the_way: "Rescan and link the existing file. The downloaded file will not replace it.",
  again: "Retry the import of this entire download after fixing the reported problem.",
  edition: "Set the movie edition and retry. HolyArrs cannot undo this choice.",
  manual: "Select a file to copy into the library for this item. Check the match and audio before importing."
};
function fact(box, label, value) {
  if (!value) return;
  var p = el("p");
  p.append(el("strong", "", label + " "), document.createTextNode(String(value)));
  box.appendChild(p);
}
function describeCopy(c) {
  if (!c) return "";
  var r = c.read || {};
  return [c.name, r.resolution && r.resolution + "p", r.codec, r.audio, (r.languages || []).join(", "),
    c.size && (c.size / 1048576).toFixed(1) + " MB"].filter(Boolean).join(" · ");
}
function samePack(rows) {
  var d = rows[0], ids = d.pack_slot_ids || [];
  return rows.length > 1 && ["show","artist"].includes(d.kind) && ids.length === rows.length &&
    rows.every(x => ids.includes(x.slot_id) && x.title_id === d.title_id && x.release_id === d.release_id && x.download_id === d.download_id);
}
function allowedFor(d, kind) {
  if (kind === "import") return d.kind === "movie" && !!d.import_file;
  if (kind === "manual") return !!d.import_folder;
  if (kind === "turn_down") return validID(d.release_id) && (!d.otherDownload || !!d.release_name);
  if (kind === "keep_in_the_way" || kind === "replace_in_the_way") return !!d.in_the_way;
  return true;
}

function reviewAction(ctx, kind, label) {
  var rows = ctx.rows.filter(d => allowedFor(d, kind));
  var pack = ["search", "turn_down", "stop"].includes(kind) && samePack(rows);
  panel(label, ctx.item.what);
  var pick = el("select"), detail = el("div"), edition = el("input"), file = el("select");
  rows.forEach(d => pick.add(new Option(decisionLabel(d), String(d.slot_id))));
  if (pack) pick.add(new Option("All " + rows.length + " pending " + (rows[0].kind === "artist" ? "tracks" : "episodes"), "all"));
  if (rows.length > 1 && kind !== "again") {
    var target = el("label", "", "Apply to");
    target.appendChild(pick); resolveBox.appendChild(target);
  }
  resolveBox.appendChild(detail);
  function selected() { return rows.find(x => String(x.slot_id) === pick.value) || rows[0]; }
  function showSelection() {
    var d = selected(), all = pick.value === "all" || kind === "again";
    var facts = el("div", "facts");
    fact(facts, all ? "Affected" : "Item", all ? rows.map(decisionLabel).join(", ") : decisionLabel(d));
    fact(facts, "Reason", d.reason || d.why);
    if (d.otherDownload) {
      fact(facts, "This download (#" + ctx.id + ")", ctx.item.download.name);
      fact(facts, "Linked release (#" + d.download_id + ")", d.release_name);
    } else fact(facts, "Release", d.release_name);
    fact(facts, "On disk", describeCopy(d.copy));
    fact(facts, "Incoming", describeCopy(d.incoming));
    if (kind === "import") fact(facts, "File", d.import_file);
    if (d.retry_at) fact(facts, "Automatic retry", new Date(d.retry_at).toLocaleString());
    detail.replaceChildren(facts);
    if (kind === "details" && d.import_folder) fact(facts, "Folder", d.import_folder);
    if (/inspected audio does not establish/i.test(d.reason) && validID(d.title_id)) {
      var audio = el("p", "", "Checking audio requirements...");
      facts.appendChild(audio);
      call("/api/v1/titles/" + d.title_id).then(function (r) {
        var versions = r.body?.versions || [];
        var match = versions.find(v => v.label === d.version);
        audio.textContent = match?.audio_languages?.length ? "Required audio: " + match.audio_languages.join(", ") :
          "Check the audio languages required for this version on the title page.";
      });
    }
    if (kind === "edition") {
      var field = el("label", "", "Movie edition");
      edition.placeholder = "e.g. Director's Cut"; edition.maxLength = 100;
      field.appendChild(edition); detail.appendChild(field);
    }
    if (kind === "manual") {
      file = el("select");
      scanFiles(d, file, detail, resolveBox.querySelector(".primary"));
    }
    if (explain[kind]) detail.appendChild(el("p", "", explain[kind]));
    if (kind === "turn_down") {
      var confirm = resolveBox.querySelector(".primary");
      confirm.textContent = d.otherDownload ? "Reject release from #" + d.download_id + " and search" : label;
      if (d.otherDownload) detail.appendChild(el("p", "danger", "This blocks the linked release from download #" + d.download_id + " for this item. The release from #" + ctx.id + " stays eligible."));
    }
    if (d.has_copy && (kind === "manual" || kind === "import"))
      detail.appendChild(el("p", "danger", "This replaces your current file. HolyArrs may delete the old file permanently, depending on your settings."));
    if (kind === "turn_down" && pick.value === "all")
      detail.appendChild(el("p", "danger", "This rejects the entire release, including other episodes or tracks in the pack."));
  }
  pick.onchange = showSelection;
  if (kind === "details") {
    showSelection();
    choice("Back to actions", "again", function () { showChoices(ctx); });
    footer();
    return;
  }
  footer(kind === "manual" ? "Import copy" : label, async function () {
    var d = selected(), all = pick.value === "all";
    if (ctx.saving || ctx !== review) return;
    resolveBox.querySelector(".error")?.remove();
    if (kind === "manual" && !file.value) return problem("Choose a file before importing.");
    if (kind === "edition" && !edition.value.trim()) return problem("Enter an edition first.");
    // Decisions can move to another release while a confirmation is open.
    ctx.saving = true;
    resolveBox.querySelectorAll("button,input,select").forEach(n => n.disabled = true);
    var save = resolveBox.querySelector(".primary");
    save.textContent = "Checking...";
    try {
      var row = ctx.item.download;
      if (rows.some(x => x.otherDownload)) {
        var view = await call("/api/v1/downloads/view?limit=50");
        if (view.status !== 200) throw Error(messageFor(view));
        row = view.body?.downloads?.find(x => x.id === ctx.id && x.phase === "needs_a_decision");
        if (!row) throw Error("This download changed. Close this window and review it again.");
      }
      var fresh = await readDecisions(row);
      var chosen = all || kind === "again" ? rows : [d];
      var changed = chosen.some(function (old) {
        var now = fresh.find(x => x.slot_id === old.slot_id);
        return !now || now.reading || ["download_id","otherDownload","title_id","release_id","release_name","since","reason","version","has_copy","import_file","import_folder","in_the_way"].some(k => old[k] !== now[k]);
      });
      if (changed || (all && !samePack(fresh)) || ((all || kind === "again") && fresh.length !== rows.length))
        throw Error("This decision changed. Close this window and review the current download.");
      save.textContent = "Saving...";
      var result = await submitDecision(d, kind, all, edition.value.trim(), file.value, ctx.id);
      if (result.status < 200 || result.status >= 300) throw Error(messageFor(result));
      if (kind === "manual" && result.body?.placed !== 1)
        throw Error(result.body?.results?.[0]?.error || "HolyArrs did not import the file.");
      ctx.saving = false;
      dismissReview();
      var outcome = { search:"Search queued", turn_down:"Release rejected, search queued", stop:"Stopped looking",
        again:"Import queued", edition:"Edition saved", manual:"File imported", import:"File imported",
        replace_in_the_way:"File replaced", keep_in_the_way:"Existing file kept" };
      setText($("notice"), outcome[kind] + " · " + ctx.item.what);
      clearTimeout(noticeTimer);
      noticeTimer = setTimeout(() => setText($("notice"), ""), 4500);
    } catch (e) {
      ctx.saving = false;
      save.parentNode.replaceChildren(actionButton("Close", dismissReview));
      problem(e.message);
    } finally { refreshActivity(); }
  });
  showSelection();
}
async function scanFiles(d, file, detail, submit) {
  submit.disabled = true;
  file.disabled = true;
  var field = el("label", "", "Downloaded file");
  field.appendChild(file);
  file.add(new Option("Scanning folder...", ""));
  detail.appendChild(field);
  var r = await call("/api/v1/manual-import/scan", "POST", {path:d.import_folder});
  if (!field.isConnected) return;
  file.replaceChildren(new Option("Select a file", ""));
  if (r.status !== 200 || !Array.isArray(r.body?.files)) {
    field.replaceChildren(el("p", "danger", r.status === 403 ?
      "Manual matching needs an approved downloads folder in Live Activity permissions. You can also use HolyArrs Import files by hand." : messageFor(r)));
    field.appendChild(actionButton("Open manual import", () => openHost("/library/import-files")));
    return;
  }
  var kind = d.kind === "artist" ? "audio" : "video";
  r.body.files.filter(x => x.path && !x.in_library && x.kind === kind).forEach(function (x) {
    var match = x.guess?.slot_id === d.slot_id ? "Suggested · " : "";
    file.add(new Option(match + (x.name || x.path) + (x.quality ? " · " + x.quality : ""), x.path));
  });
  file.disabled = file.length === 1;
  if (file.disabled) field.appendChild(el("p", "", "No " + kind + " files available to import here."));
  if (r.body.more) field.appendChild(el("p", "", "Only part of this folder was returned."));
  var chosen = el("p"); field.appendChild(chosen);
  file.onchange = function () {
    chosen.textContent = file.value;
    submit.disabled = !file.value;
  };
}
function submitDecision(d, kind, all, edition, path, downloadID) {
  var download = "/api/v1/downloads/" + downloadID;
  if (kind === "edition") return call(download + "/edition", "PUT", {edition:edition, confirm:true, retry:true});
  if (kind === "again") return call(download + "/import", "POST");
  if (kind === "manual") return call("/api/v1/manual-import", "POST", {
    items:[{path:path, slot_id:d.slot_id, mode:"copy", replace:!!d.has_copy}]
  });
  var data = {action:kind};
  if (all) data.pack = true;
  if (kind === "import") data.replace = !!d.has_copy;
  return call(decisionPath + "/" + d.slot_id + "/decide", "POST", data);
}
