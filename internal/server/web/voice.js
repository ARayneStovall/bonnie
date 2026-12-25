"use strict";

// Hold-to-talk for chat and practice. It uses $ and token from app.js, and
// working and controls from practice.js, which load first.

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

let held = false; // a talk button is down, or its words aren't written yet
let dictating = null; // the box those words will go in
let letGo = null;

// record captures sound for as long as a button is held, then adds what was
// said to that button's box.
async function record({ button, box, status, label, blocked, start, end }) {
  if (held || blocked?.()) return;
  held = true;
  dictating = box;
  start();
  speechSynthesis.cancel();
  let stream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    if (!held) {
      // Let go before the microphone was ready, as when allowing it first.
      status.textContent = "The microphone is ready. Hold the button while you talk.";
      return;
    }
    const chunks = [];
    const recorder = new MediaRecorder(stream);
    recorder.ondataavailable = (event) => chunks.push(event.data);
    const stopped = new Promise((resolve) => (recorder.onstop = resolve));
    recorder.start();
    button.classList.add("recording");
    status.textContent = "";
    label("Listening… let go when done");
    const limit = setTimeout(release, 180_000); // the server takes about 3 minutes
    await new Promise((resolve) => (letGo = resolve));
    clearTimeout(limit);
    // People let go on their last word, so listen a moment longer.
    await new Promise((resolve) => setTimeout(resolve, 400));
    recorder.stop();
    await stopped;
    label("Writing it down…");
    const text = await transcribe(new Blob(chunks, { type: recorder.mimeType }));
    if (text) box.value = (box.value.trim() + " " + text).trim();
    status.textContent = text ? "Check the words above before sending." : "I couldn't hear anything.";
  } catch (error) {
    status.textContent = "Couldn't record: " + error.message;
  } finally {
    stream?.getTracks().forEach((t) => t.stop());
    held = false;
    dictating = null;
    button.classList.remove("recording");
    end();
  }
}

function release() {
  if (letGo) letGo();
  else held = false; // not listening yet
  letGo = null;
}

// holdToTalk records for as long as the button is held, by pointer or keyboard.
function holdToTalk(talk) {
  const { button } = talk;
  button.addEventListener("pointerdown", (event) => {
    if (event.button !== 0) return;
    button.setPointerCapture(event.pointerId);
    record(talk);
  });
  button.addEventListener("pointerup", release);
  button.addEventListener("pointercancel", release);
  button.addEventListener("keydown", (event) => {
    if (event.key !== " " && event.key !== "Enter") return;
    event.preventDefault();
    if (!event.repeat) record(talk);
  });
  button.addEventListener("keyup", (event) => {
    if (event.key === " " || event.key === "Enter") release();
  });
  button.addEventListener("blur", release);
}

holdToTalk({
  button: $("talk"),
  box: answerBox,
  status: $("heard"),
  label: (text) => ($("talk").textContent = text),
  blocked: () => working,
  start: () => {
    working = true;
    controls();
  },
  end: () => {
    working = false;
    $("talk").textContent = "Hold to talk";
    controls();
  },
});

// The chat button is an icon, so what it is doing shows on the line under it.
holdToTalk({
  button: $("talk-question"),
  box: $("question"),
  status: $("question-heard"),
  label: (text) => ($("question-heard").textContent = text),
  start: () => ($("send").disabled = true),
  end: () => ($("send").disabled = busy),
});
