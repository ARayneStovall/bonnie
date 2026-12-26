"use strict";

// The token arrives after # in the address bonnie printed. Keep it for this
// tab and take it out of the address bar.
if (location.hash.length > 1) {
  sessionStorage.setItem("token", location.hash.slice(1));
  history.replaceState(null, "", location.pathname);
}
const token = sessionStorage.getItem("token") || "";

const $ = (id) => document.getElementById(id);
const reader = $("reader"), log = $("log");

// Text always goes in as text. Only HTML the server rendered uses innerHTML.
function el(tag, text, cls) {
  const e = document.createElement(tag);
  if (text) e.textContent = text;
  if (cls) e.className = cls;
  return e;
}

async function api(path, body) {
  const options = { headers: { "X-Token": token } };
  if (body) {
    options.method = "POST";
    options.headers["Content-Type"] = "application/json";
    options.body = JSON.stringify(body);
  }
  return fetch("/api/" + path, options);
}

async function get(path, body) {
  const response = await api(path, body);
  const data = await response.json();
  if (!response.ok) {
    const error = new Error(data.error);
    error.diff = data.diff;
    throw error;
  }
  return data;
}

let notes = [], version = 0, current = null;
let editing = null; // {path, hash, start, box} while a note is being edited
let opening = 0;    // so a slow reload can't replace a newer view

const unsaved = () => editing !== null && editing.box.value !== editing.start;

// leaveEditor closes the editor, asking first if that would lose typing.
function leaveEditor() {
  if (unsaved() && !confirm("Discard your unsaved changes?")) return false;
  editing = null;
  return true;
}

// Folders the reader has closed, remembered between visits.
const collapsed = new Set(JSON.parse(localStorage.getItem("collapsed") || "[]"));
const folderOf = (path) => path.split("/").slice(0, -1).join("/");

function setCollapsed(dir, closed) {
  if (closed) collapsed.add(dir);
  else collapsed.delete(dir);
  localStorage.setItem("collapsed", JSON.stringify([...collapsed]));
}

function listNotes() {
  const filter = $("filter").value.toLowerCase();
  const list = $("notes");
  list.replaceChildren();
  const folders = new Map();
  for (const note of notes) {
    if (!note.path.toLowerCase().includes(filter)) continue;
    const dir = folderOf(note.path);
    if (!folders.has(dir)) folders.set(dir, []);
    folders.get(dir).push(note);
  }
  // Sorting puts notes outside any folder first, so none sits under a heading.
  for (const dir of [...folders.keys()].sort()) {
    // A filter shows its matches, even ones in closed folders.
    const open = filter !== "" || !collapsed.has(dir);
    if (dir) {
      const heading = el("button", dir);
      heading.type = "button";
      heading.setAttribute("aria-expanded", open);
      heading.disabled = filter !== "";
      heading.onclick = () => {
        setCollapsed(dir, open);
        listNotes();
        [...list.querySelectorAll(".folder button")].find((b) => b.textContent === dir)?.focus();
      };
      const item = el("li", "", "folder");
      item.append(heading);
      list.append(item);
    }
    if (dir && !open) continue;
    for (const note of folders.get(dir)) {
      const button = el("button", note.name, note.path === current ? "current" : "");
      button.type = "button";
      button.onclick = () => openNote(note.path);
      const item = el("li");
      item.append(button);
      list.append(item);
    }
  }
}

// openNote shows a note, scrolled to a heading's line or text if given.
async function openNote(path, line, heading) {
  if (!leaveEditor()) return;
  const turn = ++opening;
  try {
    const note = await get("note?path=" + encodeURIComponent(path));
    if (turn !== opening) return;
    const keep = path === current && !line && !heading ? reader.scrollTop : 0;
    // Going to a different note opens its folder, so it shows in the list.
    if (note.path !== current) setCollapsed(folderOf(note.path), false);
    current = note.path;
    const body = el("article");
    body.innerHTML = note.html;
    const crumb = el("p", "", "crumb");
    crumb.append(el("span", note.path.replace(/\.md$/, "").split("/").join(" / ")));
    for (const tag of note.tags) crumb.append(el("span", "#" + tag, "tag"));
    const edit = el("button", "Edit", "edit");
    edit.type = "button";
    edit.onclick = () => editNote(note.path);
    crumb.append(edit);
    reader.replaceChildren(crumb, body);
    reader.scrollTop = keep;
    let target = null;
    const headings = [...body.querySelectorAll("h1,h2,h3,h4,h5,h6")];
    if (heading) target = headings.find((h) => h.textContent.toLowerCase() === heading.toLowerCase());
    if (line) target = headings.filter((h) => Number(h.id.slice(1)) <= line).pop();
    if (target) {
      target.scrollIntoView();
      target.classList.add("found");
    }
  } catch (error) {
    if (turn !== opening) return;
    current = null;
    reader.replaceChildren(el("p", error.message, "warning"));
  }
  listNotes();
}

// editNote swaps the page for the note's Markdown.
async function editNote(path) {
  const turn = ++opening;
  let note;
  try {
    note = await get("note?path=" + encodeURIComponent(path)); // as it is now
  } catch (error) {
    if (turn === opening) reader.prepend(el("p", error.message, "warning"));
    return;
  }
  if (turn !== opening) return;

  const form = el("form", "", "editor");
  const bar = el("div", "", "buttons");
  const name = el("span", note.path.replace(/\.md$/, "").split("/").join(" / "), "crumb");
  const cancel = el("button", "Cancel");
  cancel.type = "button";
  const save = el("button", "Save", "primary");
  bar.append(name, cancel, save);
  const problem = el("p", "", "warning");
  problem.setAttribute("role", "alert");
  const box = el("textarea");
  box.value = note.source;
  box.setAttribute("aria-label", "Note text");
  form.append(bar, problem, box);
  // start is read back from the box, which turns Windows line endings into \n.
  editing = { path: note.path, hash: note.hash, start: box.value, box };

  cancel.onclick = () => {
    if (leaveEditor()) openNote(note.path);
  };
  form.onsubmit = async (event) => {
    event.preventDefault();
    if (save.disabled) return;
    save.disabled = cancel.disabled = box.readOnly = true;
    problem.textContent = "";
    try {
      if (unsaved()) await get("save", { path: note.path, hash: note.hash, text: box.value });
      editing = null;
      await openNote(note.path);
      if (!$("changes").hidden) showHistory();
    } catch (error) {
      problem.textContent = "Not saved: " + error.message + ". Your text is still here.";
      save.disabled = cancel.disabled = box.readOnly = false;
    }
  };
  box.onkeydown = (event) => {
    if (event.key === "s" && (event.metaKey || event.ctrlKey)) {
      event.preventDefault();
      form.requestSubmit();
    }
  };
  reader.replaceChildren(form);
  box.focus();
  box.setSelectionRange(0, 0);
}

function diffBlock(diff) {
  const pre = el("pre", "", "diff");
  for (const line of diff.replace(/\n$/, "").split("\n")) {
    const kind = line.startsWith("+") ? "added" : line.startsWith("-") ? "removed" : line.startsWith("@@") ? "at" : "";
    pre.append(el("span", line || " ", kind));
  }
  return pre;
}

const shown = new Set(); // proposals already on screen

function proposalCard(p) {
  shown.add(p.id);
  const card = el("section", "", "proposal");
  card.append(el("h3", (p.create ? "New note: " : "Change to ") + p.path));
  if (p.reason) card.append(el("p", p.reason, "quiet"));
  for (const line of p.warnings || []) card.append(el("p", "The note would have this line twice: " + line, "warning"));
  card.append(diffBlock(p.diff));
  const buttons = el("div", "", "buttons");
  const result = el("p", "", "quiet");
  for (const [label, approve] of [["Approve", true], ["Reject", false]]) {
    const button = el("button", label, approve ? "approve" : "");
    button.type = "button";
    button.onclick = async () => {
      buttons.querySelectorAll("button").forEach((b) => (b.disabled = true));
      try {
        const done = await get("decide", { id: p.id, approve });
        result.textContent = done.saved ? "Saved. Undo it in the Changes tab." : "Rejected. Nothing was changed.";
        buttons.remove();
        // Don't pull the reader away from a note being edited.
        if (done.saved && !editing) await openNote(p.path);
      } catch (error) {
        result.textContent = error.message;
        result.className = "warning";
        buttons.remove();
      }
    };
    buttons.append(button);
  }
  card.append(buttons, result);
  return card;
}

function addAnswer(box, answer) {
  if (answer.notCovered) box.append(el("p", "Your notes don't seem to cover this.", "quiet"));
  const text = el("div");
  text.innerHTML = answer.html;
  text.addEventListener("click", (event) => {
    const cite = event.target.closest("a.cite");
    if (!cite) return;
    const source = answer.sources[cite.dataset.source - 1];
    openNote(source.path, source.line);
  });
  box.append(text);
  if (answer.unverified) box.append(el("p", "This answer isn't properly backed by your notes. Check it before relying on it.", "warning"));
  // Shown below the sources, so it doesn't read as backed by them.
  const aside = answer.outside ? el("section", "", "outside") : null;
  if (aside) {
    const example = el("div");
    example.innerHTML = answer.outside;
    aside.append(el("h3", "Not from your notes"), example);
  }
  if (answer.sources.length) {
    const list = el("ol", "", "sources");
    for (const source of answer.sources) {
      const button = el("button", source.title);
      button.type = "button";
      button.onclick = () => openNote(source.path, source.line);
      const item = el("li");
      item.append(button);
      list.append(item);
    }
    box.append(list);
  }
  if (aside) box.append(aside);
  if (answer.question) {
    const question = el("div", "", "asks");
    question.innerHTML = answer.question;
    box.append(question);
  }
  for (const p of answer.proposals) box.append(proposalCard(p));
}

async function ask(question) {
  log.append(el("p", question, "question"));
  const box = el("div", "", "answer");
  const step = el("p", "Thinking…", "quiet");
  box.append(step);
  log.append(box);
  log.scrollTop = log.scrollHeight;
  const show = (message) => {
    if (message.step) step.textContent = message.step + "…";
    if (message.error) {
      step.textContent = "That didn't work: " + message.error;
      step.className = "warning";
    }
    if (message.answer) {
      step.remove();
      addAnswer(box, message.answer);
      box.scrollIntoView({ block: "start" });
    }
  };
  try {
    const response = await api("chat", { question, learn: $("learn").checked });
    if (!response.ok) return show(await response.json());
    // One JSON object per line, as they happen.
    const stream = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let buffered = "";
    for (;;) {
      const { value, done } = await stream.read();
      if (done) break;
      const lines = (buffered + value).split("\n");
      buffered = lines.pop();
      lines.filter(Boolean).forEach((line) => show(JSON.parse(line)));
    }
  } catch (error) {
    show({ error: error.message });
  }
}

// showPanel switches the right side between chat, practice and changes.
function showPanel(name) {
  for (const panel of ["chat", "practice", "changes"]) {
    $(panel).hidden = panel !== name;
    $(panel + "-tab").setAttribute("aria-pressed", panel === name);
  }
}

async function showHistory() {
  const list = $("changes");
  let changes;
  try {
    changes = await get("history");
  } catch (error) {
    list.replaceChildren(el("p", error.message, "warning"));
    return;
  }
  list.replaceChildren();
  if (!changes.length) list.append(el("p", "Changes you approve show up here, and you can undo them.", "quiet"));
  for (const change of changes) {
    const row = el("section", "", "change");
    row.append(el("h3", change.path), el("p", change.reason, "quiet"));
    if (change.undone) {
      row.append(el("p", "Undone.", "quiet"));
    } else {
      const button = el("button", "Undo");
      button.type = "button";
      button.onclick = async () => {
        button.disabled = true;
        row.querySelectorAll(".warning, .diff").forEach((e) => e.remove());
        try {
          await get("undo", { id: change.id });
          button.replaceWith(el("p", "Undone.", "quiet"));
        } catch (error) {
          row.append(el("p", error.message, "warning"));
          if (error.diff) row.append(diffBlock(error.diff));
          button.disabled = false; // it works once the note is put back
        }
      };
      row.append(button);
    }
    list.append(row);
  }
}

// poll notices saves from Obsidian, and restores waiting changes after a reload.
async function poll() {
  try {
    const state = await get("state");
    // Only the desktop app can change vaults, so only it sends the name.
    if (state.vault) {
      $("vault").querySelector("span").textContent = state.vault;
      $("vault").setAttribute("aria-label", "Vault: " + state.vault + ". Change vault");
      $("vault").hidden = false;
    }
    if (state.version !== version) {
      version = state.version;
      notes = await get("notes");
      if (current && !editing) await openNote(current);
      else listNotes();
    }
    // While a question is in progress its own reply shows the proposals.
    if (!busy) {
      for (const p of state.pending) if (!shown.has(p.id)) log.append(proposalCard(p));
    }
  } catch (error) {
    // The editor holds typing that mustn't be thrown away.
    if (!editing) reader.replaceChildren(el("p", "Can't reach bonnie: " + error.message, "warning"));
    version = 0;
  }
  setTimeout(poll, 2000);
}

// changeVault has the app ask for a folder, then starts the page again with it.
async function changeVault() {
  if (unsaved() && !confirm("Changing vaults discards your unsaved changes. Go on?")) return;
  $("vault").disabled = true;
  try {
    const { address } = await get("vault", {});
    if (address) {
      editing = null;
      sessionStorage.setItem("token", new URL(address).hash.slice(1));
      location.reload();
      return;
    }
  } catch (error) {
    alert("Couldn't change vaults: " + error.message);
  }
  $("vault").disabled = false;
}

let busy = false;

// stayOpen holds one request open while this page is, so the desktop app can
// tell when its window has been closed.
async function stayOpen() {
  try {
    const response = await api("window");
    if (response.ok) await response.arrayBuffer(); // ends only if the server stops
  } catch {
    // The server has gone; poll says so.
  }
  setTimeout(stayOpen, 1000);
}

$("ask").addEventListener("submit", async (event) => {
  event.preventDefault();
  const question = $("question").value.trim();
  // Not while spoken words are still on their way into the box.
  if (!question || busy || dictating === $("question")) return;
  $("question-heard").textContent = "";
  busy = true;
  $("send").disabled = true;
  $("question").value = "";
  await ask(question);
  busy = false;
  $("send").disabled = false;
});
// The switch is remembered between visits. It is off until turned on.
function showLearn() {
  $("question").placeholder = $("learn").checked
    ? "Ask about an idea, or say “just tell me”"
    : "Ask about your notes, or ask for a change";
}
$("learn").checked = localStorage.getItem("learn") === "on";
$("learn").addEventListener("change", () => {
  localStorage.setItem("learn", $("learn").checked ? "on" : "off");
  showLearn();
});
showLearn();
$("question").addEventListener("keydown", (event) => {
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing) {
    event.preventDefault();
    $("ask").requestSubmit();
  }
});
$("filter").addEventListener("input", listNotes);
$("chat-tab").addEventListener("click", () => showPanel("chat"));
$("practice-tab").addEventListener("click", () => showPanel("practice"));
$("changes-tab").addEventListener("click", () => {
  showPanel("changes");
  showHistory();
});
reader.addEventListener("click", (event) => {
  const link = event.target.closest("a");
  if (!link) return;
  if (link.classList.contains("wiki")) {
    event.preventDefault();
    openNote(link.dataset.note || current, 0, link.dataset.heading);
  } else {
    // Other links leave the app, so they open in a new tab.
    link.target = "_blank";
    link.rel = "noreferrer";
  }
});
document.querySelector("aside").addEventListener("click", (event) => {
  const link = event.target.closest("a");
  if (!link) return;
  if (link.classList.contains("wiki")) {
    event.preventDefault();
    openNote(link.dataset.note, 0, link.dataset.heading);
  } else if (link.classList.contains("cite")) {
    event.preventDefault();
  } else {
    link.target = "_blank";
    link.rel = "noreferrer";
  }
});

addEventListener("beforeunload", (event) => {
  if (unsaved()) event.preventDefault();
});

poll();
stayOpen();

// The three panels can each be dragged shut. The layout is two
// boundaries across the window: the note lies between them, and a panel is shut
// when it has no width. nav and side are the widths to go back to.
const smallest = { nav: 150, note: 240, side: 280 };
const narrow = matchMedia("(max-width: 60rem)");
const usual = () => ({ nav: narrow.matches ? 192 : 240, side: 432, navShut: false, noteShut: false, sideShut: false });
const panels = Object.assign(usual(), JSON.parse(localStorage.getItem("panels") || "{}"));

// boundaries gives where the note starts and ends in a window this wide.
function boundaries(width) {
  const { navShut, noteShut, sideShut } = panels;
  let nav = navShut ? 0 : panels.nav;
  if (narrow.matches) {
    nav = Math.min(nav, width - smallest.note);
    return [nav, width];
  }
  if (noteShut) {
    const at = sideShut ? width : navShut ? 0 : Math.min(nav, width - smallest.side);
    return [at, at];
  }
  // A smaller window takes from the right panel first, then from the list.
  let side = sideShut ? 0 : panels.side;
  if (side) side = Math.max(smallest.side, Math.min(side, width - nav - smallest.note));
  if (nav) nav = Math.max(smallest.nav, Math.min(nav, width - side - smallest.note));
  return [nav, width - side];
}

function layOut() {
  const width = document.documentElement.clientWidth;
  const [from, to] = boundaries(width);
  const root = document.documentElement;
  root.style.setProperty("--nav-col", `${from}px`);
  // With the note shut the right panel takes all that is left.
  root.style.setProperty("--side-col", `${width - to}px`);
  root.classList.toggle("nav-shut", panels.navShut);
  // In a narrow window the right panel is under the note, and both stay open.
  root.classList.toggle("note-shut", panels.noteShut && !narrow.matches);
  root.classList.toggle("side-shut", panels.sideShut && !narrow.matches);
}

const keep = () => localStorage.setItem("panels", JSON.stringify(panels));

// moveEdge puts one boundary at x, pushing the other along if they meet. A
// panel dragged to under half its smallest width shuts.
function moveEdge(edge, x, [from, to]) {
  const width = document.documentElement.clientWidth;
  const snapNav = (at) => (at < smallest.nav / 2 ? 0 : Math.max(at, smallest.nav));
  const snapSide = (at) => (width - at < smallest.side / 2 ? width : Math.min(at, width - smallest.side));
  x = Math.max(0, Math.min(x, width));
  if (narrow.matches) {
    const nav = Math.min(snapNav(x), width - smallest.note);
    panels.navShut = nav === 0;
    if (nav) panels.nav = nav;
  } else {
    if (edge === "nav") [from, to] = [x, Math.max(to, x)];
    else [from, to] = [Math.min(from, x), x];
    [from, to] = [snapNav(from), snapSide(to)];
    if (to - from < smallest.note / 2) {
      const at = snapSide(snapNav(edge === "nav" ? from : to));
      from = to = at;
    } else if (to - from < smallest.note) {
      if (edge === "nav") from = snapNav(to - smallest.note);
      else to = snapSide(from + smallest.note);
    }
    panels.navShut = from === 0;
    panels.sideShut = to === width;
    panels.noteShut = from === to;
    if (from > 0 && from < width) panels.nav = from;
    if (to < width && to > from) panels.side = width - to;
  }
  layOut();
}

for (const edge of ["nav", "side"]) {
  const handle = $(edge + "-edge");
  handle.addEventListener("pointerdown", (down) => {
    if (down.button !== 0) return;
    down.preventDefault();
    const start = boundaries(document.documentElement.clientWidth);
    let moving = null;
    const move = (event) => {
      const by = event.clientX - down.clientX;
      if (!by) return;
      // Where the note is shut both edges are in one place, and the direction
      // of the drag says which side of it is being opened.
      moving ??= !narrow.matches && start[0] === start[1] ? (by > 0 ? "side" : "nav") : edge;
      moveEdge(moving, start[moving === "nav" ? 0 : 1] + by, start);
    };
    handle.setPointerCapture(down.pointerId);
    handle.classList.add("dragging");
    handle.addEventListener("pointermove", move);
    handle.addEventListener("lostpointercapture", () => {
      handle.removeEventListener("pointermove", move);
      handle.classList.remove("dragging");
      if (moving) keep();
    }, { once: true });
  });
  handle.addEventListener("keydown", (event) => {
    const way = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
    if (!way) return;
    event.preventDefault();
    const now = boundaries(document.documentElement.clientWidth);
    const at = now[edge === "nav" ? 0 : 1];
    // A step is far enough to get a shut panel open again.
    const shut = now[0] === now[1] || at === 0 || at === document.documentElement.clientWidth;
    moveEdge(edge, at + way * (shut ? 160 : 16), now);
    keep();
  });
  handle.addEventListener("dblclick", () => {
    Object.assign(panels, usual());
    keep();
    layOut();
  });
}

// Picking a note anywhere opens the note panel if it is shut.
document.addEventListener("click", (event) => {
  const picked = event.target.closest("#notes li:not(.folder) button, a.cite, a.wiki, .sources button");
  if (picked && panels.noteShut) {
    panels.noteShut = false;
    keep();
    layOut();
  }
}, true);
$("theme").addEventListener("click", switchTheme);
$("vault").addEventListener("click", changeVault);
addEventListener("resize", layOut);
layOut();
