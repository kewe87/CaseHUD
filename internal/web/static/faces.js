"use strict";

// ---------- Faces of games and launchers: the question, the choice of displays and the mark on a display ----------
Object.assign(STRINGS.de, {
  "face.ask": "{name} möchte während des Spiels ein eigenes Face zeigen.",
  "face.allow": "Erlauben", "face.deny": "Ablehnen",
  "face.switch": "Game-Faces", "face.switch.sub": "Darf eigene Faces auf den gewählten Displays zeigen.",
  "face.displays": "Displays für Faces",
  "face.offline": "{id} (nicht verbunden)",
  "face.nobar": "Vorausgewählt sind die Balkendisplays. Derzeit ist keines verbunden.",
  "face.of": "Face von {name}", "face.hide": "Ausblenden",
  "face.hide.hint": "Bleibt ausgeblendet, bis das Programm das Face beendet und neu anmeldet.",
  "face.unnamed": "Unbenanntes Programm",
  "face.only": "Es gelten nur die gewählten Displays.",
  "face.ended": "Face beendet", "face.hidden": "Face ausgeblendet", "face.paused": "Face zurzeit nicht angezeigt",
  "face.err.save": "Die Entscheidung konnte nicht gespeichert werden.",
  "face.err.choice": "Die Auswahl wurde nicht angenommen.",
  "face.err.gone": "Dieses Programm ist nicht mehr gekoppelt.",
  "face.err.hide": "Das Face konnte nicht ausgeblendet werden.",
});
Object.assign(STRINGS.en, {
  "face.ask": "{name} wants to show its own face while you play.",
  "face.allow": "Allow", "face.deny": "Deny",
  "face.switch": "Game-Faces", "face.switch.sub": "May show its own faces on the chosen displays.",
  "face.displays": "Displays for faces",
  "face.offline": "{id} (not connected)",
  "face.nobar": "Bar displays are preselected. None is connected at the moment.",
  "face.of": "Face from {name}", "face.hide": "Hide",
  "face.hide.hint": "Stays hidden until the program ends the face and registers it again.",
  "face.unnamed": "Unnamed program",
  "face.only": "Only the chosen displays apply.",
  "face.ended": "Face ended", "face.hidden": "Face hidden", "face.paused": "Face not shown at the moment",
  "face.err.save": "The decision could not be saved.",
  "face.err.choice": "The choice was not accepted.",
  "face.err.gone": "This program is not paired any more.",
  "face.err.hide": "The face could not be hidden.",
});

const QUESTION_LOCK = 800; // ms in which the controls of a new question do nothing

// guardQuestion keeps clicks meant for something else from answering a question
// that appears, or turns into another one, under the mouse. subject() names what
// is asked now ("" = nothing). The caller calls lock whenever that changes; the
// controls then do nothing for a moment, but keep their place and the focus.
// answer(control) is called for a click that counts: the control was pressed
// when the present question could be read.
function guardQuestion(controls, subject, answer) {
  let timer = 0;
  let pressed = null; // the subject when a control was pressed; "" while locked
  const locked = () => controls[0].getAttribute("aria-disabled") === "true";
  const lock = () => {
    for (const c of controls) c.setAttribute("aria-disabled", "true");
    clearTimeout(timer);
    timer = setTimeout(() => { for (const c of controls) c.removeAttribute("aria-disabled"); }, QUESTION_LOCK);
  };
  // A question that waited in a hidden window appears to the user only now.
  document.addEventListener("visibilitychange", () => { if (!document.hidden && subject()) lock(); });
  for (const c of controls) {
    const press = () => { pressed = locked() ? "" : subject(); };
    c.addEventListener("pointerdown", press);
    c.addEventListener("keydown", (e) => {
      if (e.key !== "Enter" && e.key !== " ") return;
      if (e.repeat) e.preventDefault(); // a held key answers one question only
      else press();
    });
    c.addEventListener("click", (e) => {
      const at = pressed;
      pressed = null;
      if (!subject() || locked() || (at !== null && at !== subject())) e.preventDefault(); // a switch stays as it was
      else answer(c);
    });
  }
  return { lock, locked };
}

// faceData is what the window knows about faces: the live ones and the user's
// decisions by program. access.js hands it in with every answer about access.
let faceData = { faces: [], consents: {} };
let faceSaves = 0; // counts decisions sent and answered: an answer asked for before one is out of date
let faceOpen = 0; // decisions on their way
let faceQueue = Promise.resolve(); // decisions go out one after the other

// facesCurrent says whether an answer asked for when faceSaves was asked may
// still tell the window about faces: not while a decision is on its way.
const facesCurrent = (asked) => !faceOpen && asked === faceSaves;

// sendFaceDecision sends what the user decided. The last answer has the last
// word; after an error the server is asked again.
function sendFaceDecision(method, path, body, failed) {
  faceOpen++;
  faceSaves++;
  faceQueue = faceQueue.then(async () => {
    let v, err;
    try { v = await api(method, path, body); } catch (e) { err = e; }
    faceOpen--;
    faceSaves++;
    if (err) {
      failed(err);
      await pollAccess();
    } else if (!faceOpen) {
      setFaces(v);
      renderAccess();
    }
  }).catch((e) => console.error(e)); // a step that failed never blocks the next decision
}

// The name a program gave itself, as the window shows it.
function programName(owner, name) {
  if (owner === "default") return t("acc.default");
  // A name of invisible letters only (fillers, blank Braille) would leave the
  // sentence without a subject.
  return String(name || "").replace(/[\s\p{Default_Ignorable_Code_Point}\u2800]/gu, "") ? name : t("face.unnamed");
}
// progName is that name as a node: text only, its writing direction kept to
// itself. It is shown in full, over several lines if need be, wherever the user
// decides about the program; only the marks on a display cut it (CSS), with the
// whole name in the tooltip.
const progName = (name) => el("bdi", { class: "prog-name", title: name }, name);
// named is the sentence key with the program's name in it.
function named(key, name) {
  const [before, after] = t(key, { name: "\u0000" }).split("\u0000");
  return [before, progName(name), after || ""];
}
// fill writes a sentence with a name into node, only when it changed: a tooltip
// stays while the window polls.
function fill(node, key, name) {
  const sig = LANG + "\n" + key + "\n" + name;
  if (node.dataset.sig === sig) return;
  node.dataset.sig = sig;
  node.replaceChildren(...named(key, name));
}

function setFaces(v) {
  faceData = { faces: (v && v.faces) || [], consents: (v && v.consents) || {} };
  renderFaces();
}
function renderFaces() {
  renderFaceAsk();
  renderFaceMarks();
  renderDrawerFace();
}

// ---------- the question at the first face ----------
let faceAskOwner = ""; // the program the question is about
function renderFaceAsk() {
  // Once per program; the one that waits longest first (the list has the newest first).
  const waiting = faceData.faces.filter((f) => f.state === "waiting_consent" && !faceData.consents[f.owner]);
  const f = waiting[waiting.length - 1];
  const owner = f ? f.owner : "";
  // A question that has just appeared, or is about another program now, may sit
  // under a click that was meant for something else.
  if (owner && owner !== faceAskOwner) lockFaceAsk();
  faceAskOwner = owner;
  $("#face-ask").hidden = !f;
  if (f) fill($("#face-ask-text"), "face.ask", programName(f.owner, f.ownerName));
}

const lockFaceAsk = guardQuestion([$("#face-allow"), $("#face-deny")], () => faceAskOwner,
  (button) => answerFaceAsk(faceAskOwner, button.id === "face-allow")).lock;

function answerFaceAsk(owner, allowed) {
  const banner = $("#face-ask");
  const had = banner.contains(document.activeElement);
  saveConsent(owner, allowed, []);
  if (!had) return;
  // The focus does not fall back to the page: to the next question, never to a
  // button that grants; else to the program's switch, if in sight, or the tab.
  const sw = $(`[data-focus="${CSS.escape("face:" + owner)}"]`);
  const to = !banner.hidden ? $("#face-deny") : sw && sw.offsetParent ? sw : $("button[data-tab].active");
  to.focus({ preventScroll: true });
}

// saveConsent stores the decision about a program. The window shows it at once;
// the server's answer has the last word.
function saveConsent(owner, allowed, panels) {
  faceData.consents[owner] = { ...faceData.consents[owner], allowed, panels };
  sendFaceDecision("PUT", "/api/faces/consents/" + encodeURIComponent(owner), { allowed, panels },
    (e) => toast(t(e.status === 404 ? "face.err.gone" : e.status === 400 ? "face.err.choice" : "face.err.save"), true));
  renderFaces();
  renderAccess();
}

// ---------- the access list ----------
// faceBlock is the part of a program's row that says whether it may show faces
// and on which displays; null before the user was asked, and for a program that
// may only read.
function faceBlock(id, scope) {
  const consent = faceData.consents[id];
  if (!consent || scope === "read") return null;
  const stored = consent.panels || []; // empty = every bar display
  const sw = el("input", { type: "checkbox", class: "switch", "data-focus": "face:" + id });
  sw.checked = consent.allowed;
  sw.addEventListener("change", () => saveConsent(id, sw.checked, stored));
  const box = el("div", { class: "acc-faces" },
    el("label", { class: "check-row" }, sw, el("span", {}, el("b", {}, t("face.switch")), el("small", {}, t("face.switch.sub")))));
  if (!consent.allowed) return box;

  const connected = (state ? state.panels : []).filter((p) => p.round || isBarP(p));
  const bars = connected.filter(isBarP).map((p) => p.id);
  const chosen = stored.length ? stored : bars;
  const toggle = (panel, on) => {
    let next = on ? [...chosen, panel] : chosen.filter((x) => x !== panel);
    // No display chosen means no faces: the switch goes off.
    if (!next.length) return saveConsent(id, false, []);
    // All bar displays and nothing else is the preselection: a bar connected
    // later belongs to it too.
    if (bars.length === next.length && bars.every((b) => next.includes(b))) next = [];
    saveConsent(id, true, next);
  };
  const choice = (panel, label) => {
    const input = el("input", { type: "checkbox", "data-focus": "face:" + id + ":" + panel, "data-panel-choice": panel });
    input.checked = chosen.includes(panel);
    input.addEventListener("change", () => toggle(panel, input.checked));
    return el("label", { class: "check-row" }, input, el("span", {}, label));
  };
  const away = stored.filter((x) => !connected.some((p) => p.id === x));
  box.append(el("div", { class: "acc-displays check-sub", role: "group", "aria-label": t("face.displays") },
    connected.map((p) => choice(p.id, shortName(p))),
    away.map((x) => choice(x, t("face.offline", { id: x })))));
  // Without a bar display: either the preselection waits for one, or the choice stays as it is.
  if (!bars.length) box.append(el("small", { class: "sub" }, t(stored.length ? "face.only" : "face.nobar")));
  return box;
}

// ---------- on a display ----------
const faceOn = (panel) => faceData.faces.find((f) => f.state === "shown" && (f.panels || []).includes(panel));

// The display cards say which program's face they show.
function renderFaceMarks() {
  for (const mark of $$("[data-face-panel]")) {
    const f = faceOn(mark.dataset.facePanel);
    mark.hidden = !f;
    if (f) fill(mark, "face.of", programName(f.owner, f.ownerName));
  }
}

// clearDrawerFace forgets the face of the display view, when that closes or
// turns to another display.
function clearDrawerFace() {
  const box = $("#dr-face");
  box.hidden = true;
  box.classList.remove("gone");
  box.style.minHeight = "";
  delete box.dataset.panel;
  delete box.dataset.face;
}

// The block sits below the controls of the display view, which so keep their
// place when it appears. It may appear over one of them.
let hideFace = () => {};
const drawerFaceShown = () => { const box = $("#dr-face"); return box.hidden || box.classList.contains("gone") ? "" : box.dataset.face; };
const lockHideFace = guardQuestion([$("#dr-face-hide")], drawerFaceShown, () => hideFace()).lock;

function renderDrawerFace() {
  const box = $("#dr-face"), text = $("#dr-face-text");
  if (!drawerId) return;
  if (box.dataset.panel && box.dataset.panel !== drawerId) clearDrawerFace();
  const f = faceOn(drawerId);
  if (!f) {
    if (box.hidden) return;
    // The place stays until the view closes: nothing moves under the mouse.
    // The button goes, the focus stays in the drawer.
    const focused = box.contains(document.activeElement);
    // The exact height: offsetHeight rounds, and a rounded place moves by a pixel.
    if (!box.classList.contains("gone")) box.style.minHeight = box.getBoundingClientRect().height + "px";
    box.classList.add("gone");
    const last = faceData.faces.find((x) => x.owner + "/" + x.id === box.dataset.face);
    text.textContent = t(!last ? "face.ended" : last.reason === "user" ? "face.hidden" : "face.paused");
    delete text.dataset.sig;
    if (focused) $("#drawer").focus({ preventScroll: true });
    return;
  }
  const face = f.owner + "/" + f.id;
  if (drawerFaceShown() !== face) lockHideFace();
  box.hidden = false;
  box.classList.remove("gone");
  box.style.minHeight = "";
  box.dataset.panel = drawerId;
  box.dataset.face = face;
  fill(text, "face.of", programName(f.owner, f.ownerName));
  hideFace = () => sendFaceDecision("POST",
    `/api/faces/${encodeURIComponent(f.owner)}/${encodeURIComponent(f.id)}/hide`, undefined,
    (e) => { if (e.status !== 404) toast(t("face.err.hide"), true); }); // 404: the face is gone already
}
