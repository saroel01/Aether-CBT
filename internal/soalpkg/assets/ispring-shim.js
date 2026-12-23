// ispring-shim.js — injected into served iSpring index.html so result submissions are
// redirected to the same-origin Aether webhook with the session context appended, without
// the package needing a hardcoded server URL (Requirements 9.1-9.5).
//
// The shim reads window.__AETHER__ = { webhook, attemptToken, attemptKey, title, tenantId, sid } which the
// server writes just before this script. It intercepts the browser network layer
// (XMLHttpRequest, fetch, sendBeacon, form submit) so it is resilient to iSpring player
// version differences. Any submission carrying an iSpring result field (dr/sp/tp) is sent
// to __AETHER__.webhook with attempt_token/tenant_id/sid appended.
//
// It also notifies the parent page (the Aether exam screen) via postMessage:
//   - 'aether_submission_started'  a serialized final report, before the network responds.
//   - 'aether_result'  fired for a result submission's response or transport failure, so the page can show
//                      the completion modal even before the server-side queue processes it.
//   - 'aether_quiz_opened'  the quiz starts; `restored` tells whether saved answers came back.
(function () {
  "use strict";

  // The server strips the mobile launcher before injection. Location methods are not writable.
  var A = window.__AETHER__;
  if (!A || !A.webhook) { return; }

  // Post a message to the parent window (the Aether exam screen). Failures are swallowed — the
  // shim's primary job is network redirection; postMessage is a best-effort convenience.
  function notifyParent(type, data) {
    try {
      var msg = { type: type, aether: true };
      if (data) { for (var k in data) { if (Object.prototype.hasOwnProperty.call(data, k)) { msg[k] = data[k]; } } }
      var target = (window.parent && window.parent !== window) ? window.parent : window;
      var loc = window.location;
      var targetOrigin = (loc && loc.origin && loc.origin !== "null")
        ? loc.origin
        : (loc && loc.protocol && loc.host ? (loc.protocol + "//" + loc.host) : "*");
      target.postMessage(msg, targetOrigin);
    } catch (e) { /* parent messaging is best-effort */ }
  }

  function hasResult(body) {
    if (body == null) { return false; }
    if (typeof body === "string") { return /(^|&)(dr|sp|tp)=/.test(body); }
    if (typeof FormData !== "undefined" && body instanceof FormData) {
      return body.has("dr") || body.has("sp") || body.has("tp");
    }
    return false;
  }

  // Returns the body with attempt_token/tenant_id/sid appended, preserving its type.
  function enrich(body) {
    var tok = A.attemptToken || "";
    var tid = A.tenantId || "";
    var sid = A.sid || "";
    if (typeof FormData !== "undefined" && body instanceof FormData) {
      var c = new FormData();
      body.forEach(function (v, k) { c.append(k, v); });
      c.append("attempt_token", tok);
      c.append("tenant_id", tid);
      c.append("sid", sid);
      return c;
    }
    var extra = "attempt_token=" + encodeURIComponent(tok) +
      "&tenant_id=" + encodeURIComponent(tid) +
      "&sid=" + encodeURIComponent(sid);
    return (typeof body === "string" && body.length) ? (body + "&" + extra) : extra;
  }

  function serializeBody(body) {
    if (typeof body === "string") { return body; }
    if (typeof FormData !== "undefined" && body instanceof FormData) {
      try {
        var params = new URLSearchParams();
        body.forEach(function (v, k) { params.append(k, String(v)); });
        return params.toString();
      } catch (e) { return ""; }
    }
    return "";
  }

  function captureFinalSubmission(payload) {
    if (!payload || typeof URLSearchParams === "undefined") { return; }
    var result = new URLSearchParams(payload);
    if (result.get("dr") && result.get("sp") && result.get("tp")) {
      notifyParent("aether_submission_started", { payload: payload });
    }
  }

  // A TLS proxy can return a 2xx page even when the exam server is unavailable.
  // A report counts as received only after the protocol v2 JSON receipt is confirmed.
  function reportSubmission(status, getHeader, bodyText, payload) {
    var parsed = null;
    try { parsed = JSON.parse(bodyText); } catch (e) { /* no authoritative receipt */ }
    var data = parsed && parsed.status === "success" && parsed.data;
    var result = { ok: false, status: status, payload: payload };
    if (data && typeof data.receipt_id === "string" && data.receipt_id.trim() &&
        typeof data.payload_sha256 === "string" && /^[a-f0-9]{64}$/i.test(data.payload_sha256)) {
      var state = data.submission_status;
      var received = status === 200 && (state === "accepted" || state === "grading" || state === "graded" || state === "approved");
      var quarantined = status === 202 && state === "pending_review";
      if (received || quarantined) {
        var headers = [
          ["X-Aether-Receipt-Id", data.receipt_id],
          ["X-Aether-Payload-Hash", data.payload_sha256],
          ["X-Aether-Submission-Status", state]
        ];
        if (headers.every(function (entry) {
          var value = (getHeader(entry[0]) || "").trim();
          return !value || value === entry[1];
        })) {
          result.ok = received;
          result.quarantined = quarantined;
          result.receiptId = data.receipt_id;
          result.submissionStatus = state;
          result.payloadHash = data.payload_sha256;
          answersReceived = true;
          notifyParent("aether_result", result);
          return;
        }
      }
    }
    // Forward legacy/plaintext declines verbatim for the parent to classify.
    // Proxy HTML or unrecognized JSON can never declare a lock or rejection.
    var mime = (getHeader("Content-Type") || "").split(";")[0].trim().toLowerCase();
    if (status >= 400 && mime === "text/plain") {
      result.error = (bodyText || "").trim();
      result.errorContentType = mime;
    } else {
      result.error = "Server belum mengonfirmasi penerimaan.";
    }
    notifyParent("aether_result", result);
  }

  // XMLHttpRequest
  var XHR = window.XMLHttpRequest;
  if (XHR && XHR.prototype) {
    var oOpen = XHR.prototype.open, oSend = XHR.prototype.send;
    XHR.prototype.open = function (m, u) { return oOpen.apply(this, arguments); };
    XHR.prototype.send = function (body) {
      if (hasResult(body)) {
        try {
          oOpen.call(this, "POST", A.webhook, true);
          var e = enrich(body);
          var serialized = serializeBody(e);
          captureFinalSubmission(serialized);
          this.setRequestHeader("X-Aether-Client-Protocol", "2");
          if (typeof e === "string") { this.setRequestHeader("Content-Type", "application/x-www-form-urlencoded"); }
          var self = this;
          this.addEventListener("load", function () {
            var text = "";
            try {
              if (self.responseType === "json") { text = JSON.stringify(self.response); }
              else if (!self.responseType || self.responseType === "text") { text = self.responseText || ""; }
            } catch (e) {}
            reportSubmission(self.status, function (name) { return self.getResponseHeader(name); }, text, serialized);
          });
          this.addEventListener("error", function () {
            notifyParent("aether_result", {
              ok: false,
              status: 0,
              error: "Network error",
              payload: serialized
            });
          });
          this.addEventListener("timeout", function () {
            notifyParent("aether_result", {
              ok: false,
              status: 408,
              error: "Request timeout",
              payload: serialized
            });
          });
          return oSend.call(this, e);
        } catch (err) {
          notifyParent("aether_result", {
            ok: false,
            status: 0,
            error: err && err.message ? err.message : "XHR error",
            payload: serializeBody(body)
          });
        }
      }
      return oSend.apply(this, arguments);
    };
  }

  // fetch
  if (window.fetch) {
    var oFetch = window.fetch;
    window.fetch = function (input, init) {
      init = init || {};
      if (hasResult(init.body)) {
        var enrichedBody = enrich(init.body);
        var serializedFetch = serializeBody(enrichedBody);
        captureFinalSubmission(serializedFetch);
        var headers = new Headers(init.headers || {});
        headers.set("X-Aether-Client-Protocol", "2");
        if (typeof enrichedBody === "string" && !headers.has("Content-Type")) {
          headers.set("Content-Type", "application/x-www-form-urlencoded");
        }
        init = Object.assign({}, init, { method: "POST", redirect: "error", headers: headers, body: enrichedBody });
        return oFetch.call(this, A.webhook, init).then(function (res) {
          var cloned = res.clone();
          cloned.text().then(function (txt) {
            reportSubmission(res.status, function (name) { return res.headers.get(name); }, txt, serializedFetch);
          }).catch(function () {
            reportSubmission(res.status, function () { return null; }, "", serializedFetch);
          });
          return res;
        }).catch(function (err) {
          notifyParent("aether_result", {
            ok: false,
            status: 0,
            error: err && err.message ? err.message : "Fetch network error",
            payload: serializedFetch
          });
          throw err;
        });
      }
      return oFetch.apply(this, arguments);
    };
  }

  // navigator.sendBeacon
  if (navigator && typeof navigator.sendBeacon === "function") {
    var oBeacon = navigator.sendBeacon.bind(navigator);
    navigator.sendBeacon = function (url, data) {
      if (hasResult(data)) {
        var enriched = enrich(data);
        var serializedBeacon = serializeBody(enriched);
        captureFinalSubmission(serializedBeacon);
        var queued = oBeacon(A.webhook, enriched);
        // sendBeacon does not return an HTTP status or server ACK, so never claim server acceptance.
        notifyParent("aether_result", {
          ok: false,
          status: 0,
          beacon: true,
          error: queued ? "sendBeacon queued without server ACK" : "sendBeacon queue failed",
          payload: serializedBeacon
        });
        return queued;
      }
      return oBeacon(url, data);
    };
  }

  // form submit
  if (typeof HTMLFormElement !== "undefined" && HTMLFormElement.prototype) {
    var oSubmit = HTMLFormElement.prototype.submit;
    function hidden(form, name, val) {
      var i = document.createElement("input");
      i.type = "hidden"; i.name = name; i.value = val || "";
      form.appendChild(i);
    }
    HTMLFormElement.prototype.submit = function () {
      try {
        var fd = new FormData(this);
        if (hasResult(fd)) {
          var serialized = serializeBody(fd);
          if (window.fetch && serialized) {
            // Use the wrapper so a single observer handles capture and receipt.
            window.fetch(A.webhook, { method: "POST", body: serialized }).catch(function () { /* notified by wrapper */ });
            // Prevent native navigation and double POST.
            return;
          }
          hidden(this, "attempt_token", A.attemptToken);
          hidden(this, "tenant_id", A.tenantId);
          hidden(this, "sid", A.sid);
          this.action = A.webhook;
          captureFinalSubmission(serializeBody(enrich(fd)));
        }
      } catch (e) { /* fall through */ }
      return oSubmit.apply(this, arguments);
    };
  }

  // ---- Exam settings and saved answers ----
  // The app owns every setting that decides how an exam runs, so a teacher cannot break an
  // exam by overlooking one in iSpring. QuizPlayer.start is wrapped just before the page calls
  // it. A player that does not match the known contract is started exactly as exported.
  var STORAGE_PREFIX = "ispring::"; // where the player itself keeps an unfinished quiz
  var SAVE_EVERY_MS = 2000;
  var player = null;
  var playerReady = false;
  var storageKey = "";
  var answersReceived = false; // the server confirmed the final report

  function each(list, visit) {
    for (var i = 0; Array.isArray(list) && i < list.length; i++) { if (list[i]) { visit(list[i]); } }
  }

  // Branching decides the next question from the answer just submitted. "next" is no branch:
  // iSpring writes it on every question with partial credit.
  function hasBranching(slides) {
    var found = false;
    each(slides.g, function (group) {
      each(group.S, function (slide) {
        var branching = slide.s && slide.s.B;
        if (branching && Object.keys(branching).some(function (key) {
          return key === "t" ? branching.t === "byAnswer" : branching[key] !== "next";
        })) { found = true; }
      });
    });
    return found;
  }

  // Content, keys, points, penalties, option order and random draws stay as the teacher made them.
  function applyExamSettings(root) {
    var doc = root.d, quiz = doc.s.q, reports = doc.s.r;
    reports.ss.e = true; // send the result; the interceptors above choose the address
    ["ads", "sts", "jss"].forEach(function (key) { if (reports[key]) { reports[key].e = false; } });
    quiz.t.e = false; // the schedule is the only clock
    if (!hasBranching(doc.sl)) { quiz.st = "allAtOnce"; }
    quiz.co = false;
    if (doc.sk) {
      doc.sk.um = true; // on a phone, use the player's own layout instead of a shrunken slide
      if (doc.sk.s) { doc.sk.s.p = false; } // running score
    }
    delete doc.sl.i; // cover page
    delete doc.sl.au; // name form: the student is already signed in
    each(doc.sl.g, function (group) {
      each(group.S, function (slide) {
        var set = slide.s;
        if (!set) { return; }
        if (set.t) { set.t.e = false; }
        if ("a" in set) { set.a = 1; }
        if (set.F) { set.F.gt = "none"; set.F.st = "none"; }
      });
    });
    if (instructionsSkipped()) { delete doc.sl["in"]; }
    if (A.title) { doc.T = A.title; }
  }

  // The player has no session, and so nothing to report, until the student leaves the
  // instruction pages. Handing in from there reopens the quiz without them.
  var SKIP_KEY = "aether_skip_instructions";
  function instructionsSkipped() {
    try { return !!A.attemptKey && window.sessionStorage.getItem(SKIP_KEY) === A.attemptKey; } catch (e) { return false; }
  }
  function reopenWithoutInstructions() {
    if (!A.attemptKey || instructionsSkipped()) { return false; }
    try {
      window.sessionStorage.setItem(SKIP_KEY, A.attemptKey);
      if (!instructionsSkipped()) { return false; }
      window.location.reload(); // the exam page repeats the request once the quiz has loaded
      return true;
    } catch (e) { return false; }
  }

  function sessionStarted() {
    try { return player.currentSession() !== null; } catch (e) { return true; }
  }

  function withExamSettings(data) {
    try {
      var bytes = Uint8Array.from(atob(data), function (c) { return c.charCodeAt(0); });
      var root = JSON.parse(new TextDecoder().decode(bytes));
      applyExamSettings(root);
      bytes = new TextEncoder().encode(JSON.stringify(root));
      var binary = "";
      for (var i = 0; i < bytes.length; i += 8192) {
        binary += String.fromCharCode.apply(null, bytes.subarray(i, i + 8192));
      }
      return btoa(binary);
    } catch (e) { return data; }
  }

  function readSaved() {
    try { return window.localStorage.getItem(storageKey); } catch (e) { return null; }
  }

  // The player saves only when the student moves on, so the latest choice would be lost.
  function saveProgress() {
    if (!storageKey) { return; }
    try {
      if (answersReceived) { window.localStorage.removeItem(storageKey); return; }
      if (!playerReady) { return; }
      var state = JSON.stringify(player.persistState());
      if (state !== readSaved()) { window.localStorage.setItem(storageKey, state); }
    } catch (e) { /* the quiz itself must go on without a local copy */ }
  }

  function wrapPlayer() {
    var api = window.QuizPlayer;
    if (!api || typeof api.start !== "function") { return; }
    var start = api.start;
    api.start = function () {
      var args = Array.prototype.slice.call(arguments);
      if (typeof args[1] === "string" && typeof args[2] === "string" && /^(prompt|always|never)$/.test(args[7])) {
        if (A.attemptKey) {
          // Exam computers are shared: the player would otherwise offer the previous
          // student's answers to the next one.
          args[1] += "-" + A.attemptKey;
          args[7] = "always";
          storageKey = STORAGE_PREFIX + args[1];
          notifyParent("aether_quiz_opened", { restored: readSaved() !== null });
        }
        args[2] = withExamSettings(args[2]);
        if (A.title) { document.title = A.title; }
        var onStart = args[8];
        args[8] = function (instance) {
          player = instance;
          try {
            instance.initializationCompleteEvent().addHandler(function () { playerReady = true; });
          } catch (e) { player = null; }
          return typeof onStart === "function" ? onStart.apply(this, arguments) : undefined;
        };
      }
      return start.apply(this, args);
    };
  }

  if (typeof document !== "undefined" && typeof document.addEventListener === "function") {
    // Registered in <head>, so it runs before the page's own DOMContentLoaded handler.
    document.addEventListener("DOMContentLoaded", wrapPlayer);
    window.addEventListener("pagehide", saveProgress);
    setInterval(saveProgress, SAVE_EVERY_MS);
  }

  // ---- Force-submit handler (P2) ----
  // The parent exam page posts { type: 'aether_force_submit', aether: true } when the server-
  // authoritative clock hits 0 or the student hands in. The player then composes its report from
  // every answer chosen so far, submitted or not, and sends it through the intercepts above.
  // Idempotent via forceSubmitted.
  var forceSubmitted = false;
  var PLAYER_WAIT_MS = 20000;

  // Returns false when this player does not offer the known session contract.
  function finishThroughPlayer() {
    try {
      var session = player.currentSession();
      each(session.slidePoolState().questions(), function (question) {
        try { if (!question.submitted()) { question.submit(true); } } catch (e) { /* keep the others */ }
      });
      session.finish();
      return true;
    } catch (e) { return false; }
  }

  function forceSubmitQuiz() {
    if (forceSubmitted) { return; }
    forceSubmitted = true;
    finishWhenReady(Date.now() + PLAYER_WAIT_MS);
  }

  function finishWhenReady(deadline) {
    // A page reopened after time ran out receives the request before the quiz has loaded.
    if (window.QuizPlayer && !playerReady && Date.now() < deadline) {
      setTimeout(function () { finishWhenReady(deadline); }, 200);
      return;
    }
    if (playerReady && !sessionStarted() && reopenWithoutInstructions()) { return; }
    if (playerReady && finishThroughPlayer()) { return; }
    // Fallback: find the iSpring form carrying a result payload and submit it. This relies on the
    // same hasResult() marker used by the network intercepts, so it only fires on real result forms.
    try {
      for (var i = 0; i < document.forms.length; i++) {
        var form = document.forms[i];
        if (hasResult(new FormData(form))) {
          form.submit();
          return;
        }
      }
    } catch (e2) { /* no result form available; the player may not have built one yet */ }
    // Last resort: tell the parent that force-submit found no quiz payload
    notifyParent("aether_result", { ok: false, forced: true, empty: true, error: "No iSpring quiz payload found" });
  }
  if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
    window.addEventListener("message", function (e) {
      var loc = window.location;
      var expectedOrigin = (loc && loc.origin && loc.origin !== "null")
        ? loc.origin
        : (loc && loc.protocol && loc.host ? (loc.protocol + "//" + loc.host) : "");
      if (!expectedOrigin || !e.origin || e.origin !== expectedOrigin) {
        return;
      }
      if (window.parent && e.source !== window.parent) {
        return;
      }
      var d = e && e.data;
      if (!d || typeof d !== "object" || d.aether !== true) { return; }
      if (d.type === "aether_force_submit") { forceSubmitQuiz(); }
    });
  }

  // QuizMaker exports do not share a verified runtime question/progress contract.
  // In particular, checked boxes, drag targets and rendered slides are not questions.
  // Do not report a live count from markup. Final reports are unaffected.
})();
