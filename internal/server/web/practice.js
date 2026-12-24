"use strict";

// Interview practice. It shares el, get, api, addAnswer and proposalCard with
// app.js, which loads first.

const drill = $("drill"), answerBox = $("answer");
let working = false; // a request or a recording is in progress
let finished = 0;

function controls() {
  for (const id of ["next", "submit", "save", "topic"]) $(id).disabled = working;
  // The talk button stays usable while it is being held.
  $("talk").disabled = working && !held;
}

function note(text, cls) {
  const p = el("p", text, cls || "quiet");
  drill.append(p);
  p.scrollIntoView({ block: "nearest" });
  return p;
}

$("mode-button").onclick = async () => {
  const practising = $("practice").hidden;
  $("practice").hidden = !practising;
  $("chat").hidden = practising;
  $("mode-button").textContent = practising ? "Back to chat" : "Practice interview";
  speechSynthesis.cancel();
  if (practising) await listTopics();
};

async function listTopics() {
  const chosen = $("topic").value;
  try {
    const topics = await get("practice/topics");
    $("topic").replaceChildren(...topics.map((t) => {
      const name = t.id === "" ? "Everything" : t.id.endsWith("/") ? t.id : t.id.replace(/\.md$/, "");
      const option = el("option", name + " (" + t.count + ")");
      option.value = t.id;
      return option;
    }));
    if (topics.some((t) => t.id === chosen)) $("topic").value = chosen;
    if (!topics.length) note("None of your notes has a \"Questions to test myself\" section.", "warning");
  } catch (error) {
    note(error.message, "warning");
  }
}

// say reads text aloud with a voice on this computer. Some of the browser's
// voices send the text to a server to be spoken, so those are never used.
function say(text) {
  speechSynthesis.cancel();
  if (!$("speak").checked) return;
  const voices = speechSynthesis.getVoices().filter((v) => v.localService && v.lang.startsWith("en"));
  // Downloaded Premium and Enhanced voices sound much less robotic.
  const better = (tag) => voices.filter((v) => v.name.includes(tag))
    .sort((a, b) => (b.lang === "en-US") - (a.lang === "en-US"))[0];
  const voice = better("(Premium)") || better("(Enhanced)") ||
    voices.find((v) => v.default) || voices.find((v) => v.name === "Samantha") ||
    voices.find((v) => v.lang === "en-US");
  if (!voice) return;
  const speech = new SpeechSynthesisUtterance(text);
  speech.voice = voice;
  speechSynthesis.speak(speech);
}
speechSynthesis.getVoices(); // the first call starts loading them

function asked(label, html) {
  const box = el("section", "", "proposal");
  const text = el("div");
  text.innerHTML = html;
  box.append(el("h3", label), text);
  drill.append(box);
  box.scrollIntoView({ block: "start" });
  say(text.textContent);
}

async function step(work) {
  working = true;
  controls();
  const waiting = note("Thinking…");
  try {
    await work();
  } catch (error) {
    note("That didn't work: " + error.message, "warning");
  }
  waiting.remove();
  working = false;
  controls();
}

$("next").onclick = () => step(async () => {
  const question = await get("practice/next", { topic: $("topic").value });
  drill.replaceChildren();
  answerBox.value = "";
  $("heard").textContent = "";
  $("reply").hidden = false;
  $("next").textContent = "Another question";
  asked("From " + question.note, question.html);
});

$("reply").addEventListener("submit", (event) => {
  event.preventDefault();
  const text = answerBox.value.trim();
  if (!text || working) return;
  speechSynthesis.cancel();
  step(async () => {
    const mine = note(text, "question");
    let result;
    try {
      result = await get("practice/answer", { text });
    } catch (error) {
      mine.remove(); // the answer is still in the box, to send again
      throw error;
    }
    answerBox.value = "";
    $("heard").textContent = "";
    if (result.followUp) return asked("Follow-up", result.followUp);
    const box = el("div", "", "answer");
    drill.append(box);
    addAnswer(box, result.feedback);
    box.scrollIntoView({ block: "start" });
    $("reply").hidden = true;
    $("next").textContent = "Next question";
    finished++;
    $("save").hidden = false;
  });
});

$("save").onclick = () => step(async () => {
  busy = true; // so the two-second check doesn't show the card in the chat too
  try {
    const card = proposalCard(await get("practice/save", {}));
    drill.append(card);
    card.scrollIntoView({ block: "start" });
  } finally {
    busy = false;
  }
});

// wav turns a recording into 16 kHz mono WAV, which Gemini accepts.
async function wav(blob) {
  const context = new AudioContext();
  const sound = await context.decodeAudioData(await blob.arrayBuffer());
  await context.close();
  const rate = 16000;
  const offline = new OfflineAudioContext(1, Math.ceil(sound.duration * rate), rate);
  const source = offline.createBufferSource();
  source.buffer = sound;
  source.connect(offline.destination);
  source.start();
  const samples = (await offline.startRendering()).getChannelData(0);
  const view = new DataView(new ArrayBuffer(44 + samples.length * 2));
  const ascii = (at, s) => [...s].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)));
  ascii(0, "RIFF");
  view.setUint32(4, 36 + samples.length * 2, true);
  ascii(8, "WAVEfmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true); // uncompressed
  view.setUint16(22, 1, true); // one channel
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  ascii(36, "data");
  view.setUint32(40, samples.length * 2, true);
  samples.forEach((s, i) => view.setInt16(44 + i * 2, Math.max(-1, Math.min(1, s)) * 32767, true));
  return view.buffer;
}

async function transcribe(blob) {
  const response = await fetch("/api/transcribe", {
    method: "POST",
    headers: { "X-Token": token, "Content-Type": "audio/wav" },
    body: await wav(blob),
  });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error);
  return data.text;
}

let held = false;
const talk = $("talk"), heard = $("heard");

// record captures sound for as long as the button is held, then adds what was
// said to the answer box.
async function record() {
  if (held || working) return;
  held = true;
  working = true;
  controls();
  speechSynthesis.cancel();
  let stream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    if (!held) {
      // Let go before the microphone was ready, as when allowing it first.
      heard.textContent = "The microphone is ready. Hold the button while you talk.";
      return;
    }
    const chunks = [];
    const recorder = new MediaRecorder(stream);
    recorder.ondataavailable = (event) => chunks.push(event.data);
    const stopped = new Promise((resolve) => (recorder.onstop = resolve));
    recorder.start();
    talk.classList.add("recording");
    talk.textContent = "Listening… let go when done";
    heard.textContent = "";
    const limit = setTimeout(release, 180_000); // the server takes about 3 minutes
    await new Promise((resolve) => (letGo = resolve));
    clearTimeout(limit);
    // People let go on their last word, so listen a moment longer.
    await new Promise((resolve) => setTimeout(resolve, 400));
    recorder.stop();
    await stopped;
    talk.textContent = "Writing it down…";
    const text = await transcribe(new Blob(chunks, { type: recorder.mimeType }));
    if (text) answerBox.value = (answerBox.value.trim() + " " + text).trim();
    heard.textContent = text ? "Check the words above before sending." : "I couldn't hear anything.";
  } catch (error) {
    heard.textContent = "Couldn't record: " + error.message;
  } finally {
    stream?.getTracks().forEach((t) => t.stop());
    held = false;
    working = false;
    talk.classList.remove("recording");
    talk.textContent = "Hold to talk";
    controls();
  }
}

let letGo = null;
function release() {
  if (letGo) letGo();
  else held = false; // not listening yet
  letGo = null;
}

talk.addEventListener("pointerdown", (event) => {
  if (event.button !== 0) return;
  talk.setPointerCapture(event.pointerId);
  record();
});
talk.addEventListener("pointerup", release);
talk.addEventListener("pointercancel", release);
talk.addEventListener("keydown", (event) => {
  if (event.key !== " " && event.key !== "Enter") return;
  event.preventDefault();
  if (!event.repeat) record();
});
talk.addEventListener("keyup", (event) => {
  if (event.key === " " || event.key === "Enter") release();
});
talk.addEventListener("blur", release);
