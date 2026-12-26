"use strict";

// Interview practice. It shares el, get, api, addAnswer and proposalCard with
// app.js, which loads first.

const drill = $("drill"), answerBox = $("answer");
let working = false; // a request or a recording is in progress
let finished = 0;
let hintsLeft = true; // for the question now waiting
let covered = null; // the answer hidden while it is said back

function controls() {
  for (const id of ["next", "submit", "save", "topic", "dunno"]) $(id).disabled = working;
  $("hint").disabled = working || !hintsLeft;
  // The talk button stays usable while it is being held.
  $("talk").disabled = working && dictating !== answerBox;
}

function note(text, cls) {
  const p = el("p", text, cls || "quiet");
  drill.append(p);
  p.scrollIntoView({ block: "nearest" });
  return p;
}

$("practice-tab").addEventListener("click", listTopics);
for (const id of ["chat-tab", "changes-tab"]) $(id).addEventListener("click", () => speechSynthesis.cancel());

async function listTopics() {
  const chosen = $("topic").value;
  try {
    const topics = await get("practice/topics");
    $("topic").replaceChildren(...topics.map((t) => {
      const name = t.id === "" ? "Everything" : t.id.endsWith("/") ? t.id : t.id.replace(/\.md$/, "");
      const option = el("option", name + " (" + t.count + (t.due ? ", " + t.due + " due" : "") + ")");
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
  const box = el("section", "", "asked");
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
  covered = null;
  $("help").hidden = false;
  answerBox.value = "";
  $("heard").textContent = "";
  $("reply").hidden = false;
  $("next").textContent = "Another question";
  let label = "From " + question.note;
  if (question.again) {
    const [year, month, day] = question.again.day.split("-").map(Number);
    const when = new Date(year, month - 1, day).toLocaleDateString(undefined, { month: "short", day: "numeric" });
    label += (question.again.verdict === "partial" ? " · partly right on " : " · missed on ") + when;
  }
  hintsLeft = true;
  asked(label, question.html);
});

$("reply").addEventListener("submit", (event) => {
  event.preventDefault();
  const text = answerBox.value.trim();
  if (text) send({ text }, text);
});

// Enter sends, as in chat.
answerBox.addEventListener("keydown", (event) => {
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing) {
    event.preventDefault();
    $("reply").requestSubmit();
  }
});

$("dunno").onclick = () => send({ unknown: true }, "I don't know.");

$("hint").onclick = () => {
  if (working) return;
  speechSynthesis.cancel();
  step(async () => {
    const result = await get("practice/hint", {});
    hintsLeft = !result.none && result.more;
    if (result.none) return note("I couldn't find a hint in this note.");
    asked("Hint", result.hint);
  });
};

// send gives an answer, or says there isn't one. shown is what appears as said.
function send(request, shown) {
  if (working) return;
  speechSynthesis.cancel();
  step(async () => {
    const mine = note(shown, "question");
    let result;
    try {
      result = await get("practice/answer", request);
    } catch (error) {
      mine.remove(); // the answer is still in the box, to send again
      throw error;
    }
    answerBox.value = "";
    $("heard").textContent = "";
    if (result.followUp) {
      hintsLeft = true;
      return asked("Follow-up", result.followUp);
    }
    const box = el("div", "", "answer");
    drill.append(box);
    addAnswer(box, result.feedback);
    if (result.retried) {
      if (covered) covered.hidden = false;
      covered = null;
      box.scrollIntoView({ block: "start" });
      $("reply").hidden = true;
      return;
    }
    if (result.againIn) note("I'll ask this again " + (result.againIn === 1 ? "tomorrow" : "in " + result.againIn + " days") + (result.hinted ? ", since you had a hint." : "."));
    if (result.notKept) note("That result couldn't be saved: " + result.notKept, "warning");
    if (result.canRetry) offerRetry(box);
    if (result.canAdd) offerQuestion();
    box.scrollIntoView({ block: "start" });
    $("reply").hidden = true;
    listTopics(); // the number due may have changed
    $("next").textContent = "Next question";
    finished++;
    $("save").hidden = false;
  });
}

// offerRetry shows a button that asks the same question again, with the
// feedback hidden so it has to come from memory.
function offerRetry(feedback) {
  const button = el("button", "Say it back");
  button.type = "button";
  button.onclick = () => {
    if (working) return;
    speechSynthesis.cancel();
    step(async () => {
      const question = await get("practice/retry", {});
      button.remove();
      covered = feedback;
      feedback.hidden = true;
      $("help").hidden = true;
      $("reply").hidden = false;
      asked("In your own words", question.html);
      answerBox.focus();
    });
  };
  drill.append(button);
}

// offerQuestion shows a button that asks for a self-test question about what
// was just missed. It comes back as a change to approve.
function offerQuestion() {
  const button = el("button", "Add a question about what I missed");
  button.type = "button";
  button.onclick = () => {
    if (working) return;
    step(async () => {
      busy = true; // so the two-second check doesn't show the card in the chat too
      try {
        const result = await get("practice/add-question", {});
        button.remove();
        if (result.none) return note("I couldn't find a new question the note answers, so nothing is proposed.");
        const card = proposalCard(result.proposal);
        drill.append(card);
        card.scrollIntoView({ block: "start" });
      } finally {
        busy = false;
      }
    });
  };
  drill.append(button);
}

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
