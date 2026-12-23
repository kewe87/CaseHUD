"use strict";

// ---------- Access of other programs: the request dialog and the list in the settings ----------
Object.assign(STRINGS.de, {
  "acc.title": "Zugänge",
  "acc.empty": "Kein Programm verbunden. Programme fragen den Zugriff selbst an.",
  "acc.default": "Standard-Zugang", "acc.default.sub": "Token aus api.json, z. B. für CouchHUD",
  "acc.scope.read": "Nur lesen", "acc.scope.control": "Steuern", "acc.scope.faces": "Nur Faces",
  "acc.scope.faces.sub": "Eigene, temporäre Faces auf erlaubten Displays zeigen. Kein Zugriff auf Kühlung und Beleuchtung.",
  "acc.sys": "Auch System erlauben (Beenden, Updates)", "acc.sys.sub": "Nur mit „Steuern“. Das Programm kann CaseHUD beenden und aktualisieren.",
  "acc.sys.asked": "Angefragt: auch System.",
  "acc.waiting": "wartet auf Abholung",
  "acc.rights": "Rechte: {scope}", "acc.used": "zuletzt verwendet: {when}",
  "acc.never": "nie", "acc.now": "gerade eben", "acc.min": "vor {n} Min.", "acc.hour": "vor {n} Std.", "acc.day": "vor {n} Tagen",
  "acc.temp": "bis CaseHUD beendet wird",
  "acc.change": "Rechte ändern", "acc.revoke": "Entziehen", "acc.renew": "Erneuern", "acc.cancel": "Abbrechen",
  "acc.change.title": "Rechte von „{name}“ ändern", "acc.change.sub": "Aktuell: {scope}",
  "acc.change.apply": "Übernehmen",
  "acc.change.text": "Die Änderung gilt sofort.",
  "acc.revoke.title": "Zugriff entziehen", "acc.revoke.text": "„{name}“ verliert den Zugriff sofort. Eine neue Anfrage muss erneut bestätigt werden.",
  "acc.renew.title": "Standard-Zugang erneuern", "acc.renew.text": "Der Token in api.json wird ersetzt, der alte endet sofort. Programme, die ihn nur beim Start lesen, müssen neu gestartet werden.",
  "acc.req.title": "{name} möchte auf CaseHUD zugreifen", "acc.req.sub": "Anfrage über {via}",
  "acc.req.deny": "Ablehnen",
  "acc.req.hint.read": "Nur lesen: Zustand, Sensoren und Vorschauen abrufen.",
  "acc.req.hint.control": "Steuern: zusätzlich Displays, Beleuchtung und Kühlung ändern. Nur bei bekannten Programmen erlauben.",
  "acc.req.hint.faces": "Nur Faces: nur eigene, temporäre Faces auf erlaubten Displays zeigen.",
  "acc.req.n": "Anfrage {i} von {n}",
  "acc.remember": "Merken", "acc.remember.sub": "Der Zugriff bleibt nach einem Neustart erhalten. Sonst gilt er, bis CaseHUD beendet wird.",
  "acc.via.api": "API", "acc.via.mcp": "MCP",
});
Object.assign(STRINGS.en, {
  "acc.title": "Access",
  "acc.empty": "No program connected. Programs ask for access themselves.",
  "acc.default": "Default access", "acc.default.sub": "Token from api.json, e.g. for CouchHUD",
  "acc.scope.read": "Read only", "acc.scope.control": "Control", "acc.scope.faces": "Faces only",
  "acc.scope.faces.sub": "Show its own temporary faces on allowed displays. No access to cooling or lighting.",
  "acc.sys": "Also allow System (quit, updates)", "acc.sys.sub": "Only with “Control”. The program can quit and update CaseHUD.",
  "acc.sys.asked": "Requested: System as well.",
  "acc.waiting": "waiting to be collected",
  "acc.rights": "Rights: {scope}", "acc.used": "last used: {when}",
  "acc.never": "never", "acc.now": "just now", "acc.min": "{n} min ago", "acc.hour": "{n} h ago", "acc.day": "{n} days ago",
  "acc.temp": "until CaseHUD quits",
  "acc.change": "Change rights", "acc.revoke": "Revoke", "acc.renew": "Renew", "acc.cancel": "Cancel",
  "acc.change.title": "Change rights of “{name}”", "acc.change.sub": "Now: {scope}",
  "acc.change.apply": "Apply",
  "acc.change.text": "The change applies at once.",
  "acc.revoke.title": "Revoke access", "acc.revoke.text": "“{name}” loses its access at once. A new request has to be confirmed again.",
  "acc.renew.title": "Renew default access", "acc.renew.text": "The token in api.json is replaced and the old one ends at once. Programs that read it only at start have to be restarted.",
  "acc.req.title": "{name} wants to access CaseHUD", "acc.req.sub": "Request through {via}",
  "acc.req.deny": "Deny",
  "acc.req.hint.read": "Read only: fetch status, sensors and previews.",
  "acc.req.hint.control": "Control: also change displays, lighting and cooling. Only for programs you know.",
  "acc.req.hint.faces": "Faces only: just show its own temporary faces on allowed displays.",
  "acc.req.n": "Request {i} of {n}",
  "acc.remember": "Remember", "acc.remember.sub": "The access stays after a restart. Otherwise it lasts until CaseHUD quits.",
  "acc.via.api": "API", "acc.via.mcp": "MCP",
});
applyI18n();

let access = { clients: [], pending: [], api: false, mcp: false };
let accessReqID = ""; // the request the dialog shows

const scopeName = (s, sys) => t(s === "control" ? "acc.scope.control" : s === "faces" ? "acc.scope.faces" : "acc.scope.read") + (sys ? " + System" : "");

function accessWhen(iso) {
  if (!iso) return t("acc.never");
  const sec = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (sec < 60) return t("acc.now");
  if (sec < 3600) return t("acc.min", { n: Math.floor(sec / 60) });
  if (sec < 86400) return t("acc.hour", { n: Math.floor(sec / 3600) });
  return t("acc.day", { n: Math.floor(sec / 86400) });
}

// askAccess shows the shared notice dialog with texts that carry a program name.
function askAccess({ title, sub = "", text, ok, cancel, extra = undefined, icon = "" }) {
  const p = notice({ title: "acc.cancel", sub: "acc.cancel", paras: [], ok, cancel, icon: icon || "i" });
  $("#notice-title").replaceChildren(...[title].flat());
  $("#notice-sub").textContent = sub || "";
  $("#notice-body").replaceChildren(el("p", {}, text), ...(extra || []));
  return p;
}

// takeAccess shows an answer about access; it carries the faces too. asked is
// faceSaves as it was when the answer was asked for.
function takeAccess(v, asked) {
  access = v;
  if (facesCurrent(asked)) setFaces(v.faces);
  renderAccess();
}

async function accessCall(method, path, body) {
  const asked = faceSaves;
  try {
    takeAccess(await api(method, path, body), asked);
    return true;
  } catch (e) {
    toast(e.message, true);
    return false;
  }
}

// An AI app set up through the AI connection appears once, under its own name, and is disconnected there.
const accessApp = (c) => (c.interface === "mcp" && typeof aiAppFor === "function" ? aiAppFor(c.name) : null);

// accessSub is the line under a program's name. Its "last used" moves with the clock.
function accessSub(c) {
  const rights = t("acc.rights", { scope: scopeName(c.scope, c.system) });
  const meta = [t("acc.via." + c.interface), rights, c.waiting ? t("acc.waiting") : t("acc.used", { when: accessWhen(c.lastUsed) })];
  if (!c.remember && !c.waiting) meta.push(t("acc.temp"));
  return c.builtin ? t("acc.default.sub") + " · " + [rights, meta[2]].join(" · ") : meta.join(" · ");
}

function accessRow(c) {
  const app = accessApp(c);
  const name = c.builtin ? t("acc.default") : app ? app.name : programName(c.id, c.name);
  const actions = el("div", { class: "acc-actions" });
  const revoke = () => el("button", { class: "ghost", "data-acc": "revoke", onclick: async () => {
    if (!(await askAccess({ title: t("acc.revoke.title"), text: named("acc.revoke.text", programName(c.id, c.name)), ok: "acc.revoke", cancel: "acc.cancel", icon: "!" }))) return;
    if (await accessCall("DELETE", "/api/access/clients/" + encodeURIComponent(c.id))) toast(t("saved"));
  } }, t("acc.revoke"));
  if (c.waiting) {
    actions.append(revoke());
  } else if (c.builtin) {
    actions.append(el("button", { class: "ghost", "data-acc": "renew", onclick: async () => {
      if (!(await askAccess({ title: t("acc.renew.title"), text: t("acc.renew.text"), ok: "acc.renew", cancel: "acc.cancel", icon: "!" }))) return;
      if (await accessCall("DELETE", "/api/access/clients/default")) toast(t("saved"));
    } }, t("acc.renew")));
  } else {
    actions.append(
      el("button", { class: "ghost", "data-acc": "change", onclick: async () => {
        // The same choice as everywhere: a pair of radio buttons, System as an indented switch below.
        const radio = (value) => {
          const input = el("input", { type: "radio", name: "acc-chg-scope", value, id: "acc-chg-" + value });
          input.checked = c.scope === value;
          const sub = t(value === "faces" ? "acc.scope.faces.sub" : "ai.scope." + value + ".sub");
          return [input, el("label", { class: "check-row" }, input, el("span", {}, el("b", {}, t("acc.scope." + value)), el("small", {}, sub)))];
        };
        const [rd, rdRow] = radio("read");
        const [ctl, ctlRow] = radio("control");
        // Faces are for programs of the API; an MCP client never gets them.
        const [fc, fcRow] = c.interface === "mcp" ? [null, null] : radio("faces");
        const sys = el("input", { type: "checkbox", class: "switch", id: "acc-chg-system" });
        sys.checked = !!c.system;
        const sysRow = el("label", { class: "check-row check-sub" }, sys, el("span", {}, el("b", {}, t("acc.sys")), el("small", {}, t("acc.sys.sub"))));
        sys.disabled = !ctl.checked;
        const sync = () => { if (!ctl.checked) sys.checked = false; sys.disabled = !ctl.checked; };
        ctl.addEventListener("change", sync);
        rd.addEventListener("change", sync);
        if (fc) fc.addEventListener("change", sync);
        if (!(await askAccess({ title: named("acc.change.title", programName(c.id, c.name)), sub: t("acc.change.sub", { scope: scopeName(c.scope, c.system) }),
          text: t("acc.change.text"), ok: "acc.change.apply", cancel: "acc.cancel", extra: [rdRow, ctlRow, sysRow, ...(fcRow ? [fcRow] : [])] }))) return;
        const body = { scope: ctl.checked ? "control" : fc && fc.checked ? "faces" : "read", system: ctl.checked && sys.checked };
        if (await accessCall("PUT", "/api/access/clients/" + encodeURIComponent(c.id), body)) toast(t("saved"));
      } }, t("acc.change")),
      app
        ? el("button", { class: "ghost", "data-acc": "revoke", onclick: () => aiDisconnect(app) }, t("ai.disconnect"))
        : revoke(),
    );
  }
  return el("div", { class: "row", "data-client": c.id },
    el("div", { class: "row-text" }, el("b", {}, progName(name)), el("small", {}, accessSub(c))), actions, faceBlock(c.id, c.scope));
}

// accessSig is everything the list shows, without "last used".
const accessSig = () => JSON.stringify([LANG,
  access.clients.map((c) => [{ ...c, lastUsed: "" }, accessApp(c)?.name, faceData.consents[c.id]]),
  (state ? state.panels : []).filter((p) => p.round || isBarP(p)).map((p) => [p.id, shortName(p), isBarP(p)])]);

let accessShown = ""; // accessSig of the list as built
let accessPressed = false; // a mouse button is down in the list
let accessStale = false; // a build waits for its release

function renderAccess() {
  const list = $("#access-list");
  if (!list) return;
  keepAccessGroup();
  // A new element under a pressed button would swallow the click: build only
  // when something changed, and not while the list is being clicked.
  const sig = accessSig();
  accessStale = sig !== accessShown && accessPressed;
  if (sig !== accessShown && !accessPressed) {
    const rows = access.clients.map(accessRow);
    // The keyboard stays on the control it was on; a display box that left the
    // list hands it to the program's switch.
    const focused = list.contains(document.activeElement) ? /** @type {HTMLElement} */ (document.activeElement).dataset.focus : "";
    list.replaceChildren(...(rows.length ? rows : [el("div", { class: "row" }, el("div", { class: "row-text" }, el("small", { "data-i18n": "acc.empty" }, t("acc.empty"))))]));
    accessShown = sig; // only now: a build that failed is tried again
    if (focused) {
      const at = (key) => $(`[data-focus="${CSS.escape(key)}"]`, list);
      (at(focused) || at(focused.replace(/^(face:[^:]*):.*$/, "$1")))?.focus({ preventScroll: true });
    }
  }
  for (const c of access.clients) {
    const line = $(`[data-client="${CSS.escape(c.id)}"] .row-text > small`, list);
    const text = accessSub(c);
    if (line && line.textContent !== text) line.textContent = text;
  }
  showAccessRequest();
}

$("#access-list").addEventListener("pointerdown", () => { accessPressed = true; }, true);
// The click follows the release at once; the build waits until it has happened.
function releaseAccess() {
  accessPressed = false;
  if (accessStale) setTimeout(() => { if (accessStale && !accessPressed) renderAccess(); });
}
for (const ev of ["pointerup", "pointercancel", "contextmenu"]) window.addEventListener(ev, releaseAccess, true);
window.addEventListener("blur", releaseAccess); // the window only: blur does not bubble

// The group "Access" belongs to the expert mode, but a stored decision about
// faces must stay within reach. While the user looks at it, it does not go.
function keepAccessGroup() {
  const group = $("#set-access");
  const needed = access.clients.some((c) => faceData.consents[c.id]);
  if (!needed && !expert && group.classList.contains("keep") && group.offsetParent) {
    const r = group.getBoundingClientRect();
    if (r.bottom > 0 && r.top < window.innerHeight) return;
  }
  group.classList.toggle("keep", needed);
  $('#set-nav [data-target="set-access"]').classList.toggle("keep", needed);
}

// showAccessRequest asks about the oldest open request; it ends when the request is gone.
function showAccessRequest() {
  const dlg = $("#access-req");
  const req = access.pending[0];
  if (!req) {
    if (dlg.open) dlg.close();
    accessReqID = "";
    return;
  }
  $("#access-count").textContent = access.pending.length > 1 ? t("acc.req.n", { i: 1, n: access.pending.length }) : "";
  if (accessReqID === req.id && dlg.open) return;
  accessReqID = req.id;
  $("#access-title").replaceChildren(...named("acc.req.title", programName(req.id, req.name)));
  $("#access-sub").textContent = t("acc.req.sub", { via: t("acc.via." + req.interface) });
  $("#access-hint").textContent = t(req.scope === "faces" ? "acc.scope.faces.sub" : req.scope === "control" ? "acc.req.hint.control" : "acc.req.hint.read") +
    (req.system ? " " + t("acc.sys.asked") : "");
  $("#access-faces-hint").hidden = !(req.scope === "control" && req.interface !== "mcp");
  $("#access-remember").checked = false;
  $("#access-system").checked = false; // never on by itself
  $("#access-system-row").hidden = req.scope !== "control";
  // What was asked for, or less. A request for faces can only be given faces;
  // an MCP client never gets them.
  $("#access-read").hidden = req.scope === "faces";
  $("#access-faces").hidden = req.scope === "read" || req.interface === "mcp";
  $("#access-control").hidden = req.scope !== "control";
  accessGuard.lock(); // the click under way may be meant for what was here before
  if (!dlg.open) dlg.showModal();
  $("#access-deny").focus(); // never a button that grants
}

const ACCESS_ANSWERS = { // by button; the switches answer nothing
  "access-deny": () => decideAccess(false),
  "access-read": () => decideAccess(true, "read"),
  "access-faces": () => decideAccess(true, "faces"),
  "access-control": () => decideAccess(true, "control"),
};
const accessGuard = guardQuestion(["access-deny", "access-read", "access-faces", "access-control", "access-system", "access-remember"].map((id) => $("#" + id)),
  () => accessReqID, (control) => ACCESS_ANSWERS[control.id]?.());

let accessSending = ""; // the request whose answer is on its way: it gets one only

async function decideAccess(allow, scope) {
  const system = allow && scope === "control" && $("#access-system").checked;
  const id = accessReqID;
  if (!id || id === accessSending) return;
  accessSending = id;
  try {
    await sendAccessAnswer(id, { allow, scope: scope || "", system, remember: $("#access-remember").checked });
  } finally {
    if (accessSending === id) accessSending = "";
  }
}

async function sendAccessAnswer(id, answer) {
  const asked = faceSaves;
  let v;
  try {
    v = await api("POST", "/api/access/requests/" + encodeURIComponent(id), answer);
  } catch (e) {
    if (e.status !== 404) toast(e.message, true); // gone: expired or answered elsewhere
    await pollAccess();
    return;
  }
  // A poll may have moved the dialog on to the next request meanwhile.
  if (accessReqID === id) accessReqID = "";
  takeAccess(v, asked);
}
// Esc is a refusal: a request is never left open by accident. Like a click, it
// counts only for a request that could be read, and a held key answers one.
$("#access-req").addEventListener("keydown", (e) => { if (e.key === "Escape" && e.repeat) e.preventDefault(); });
$("#access-req").addEventListener("cancel", (e) => { e.preventDefault(); if (!accessGuard.locked()) decideAccess(false); });
// A second Esc closes a dialog without asking: an open request comes straight back.
$("#access-req").addEventListener("close", () => { if (accessReqID && access.pending[0]?.id === accessReqID) showAccessRequest(); });

async function pollAccess() {
  if (document.hidden) return;
  const asked = faceSaves;
  let v;
  try { v = await api("GET", "/api/access"); } catch (e) { return; }
  takeAccess(v, asked);
}
// Shown faces and questions are polled to their end, even when the switches went off.
setInterval(() => { if (state && state.settings && (state.settings.api || state.settings.mcp || access.pending.length || faceData.faces.length)) pollAccess(); }, 2000);
document.addEventListener("visibilitychange", () => { if (!document.hidden) pollAccess(); });
pollAccess();
