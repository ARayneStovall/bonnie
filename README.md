# Bonnie

Ask questions about your [Obsidian](https://obsidian.md) notes, have changes
suggested to them, and practise interview questions from them out loud. Written
in Go. It runs on your computer and uses Google's Gemini as the model.

The rule throughout: **the model proposes, and the program checks, shows and
writes.** The model never writes a file.

![An answer with a citation, opened beside the note it came from](docs/ask.png)

## Try it on the sample notes

You need Go (the version in `go.mod` or newer) and, for anything that uses the
model, a free [Gemini API key](https://aistudio.google.com/apikey). The sample
notes in `examples/notes` are made up for this, so nothing of yours is sent.

```sh
go build ./cmd/bonnie

# No key needed, nothing leaves your computer
./bonnie search --vault examples/notes heap
./bonnie index --vault examples/notes --gaps
./bonnie eval --vault examples/notes examples/questions.json

# Needs a key
export GEMINI_API_KEY=your-key
cp -R examples/notes /tmp/sample-notes      # so approved changes don't edit the repo
./bonnie serve --vault /tmp/sample-notes # open the address it prints
```

In the page, try:

1. Ask *why does a hash table slow down as it fills up?* and click the citation.
2. Ask *add a self-test question to my Heap note about what push and pop cost*,
   read the change, approve it, then undo it under **Changes**.
3. Open the **Practice** tab, pick a note and answer a question.

To use your own vault, pass its folder to `--vault`, or set `BONNIE_VAULT`.
Settings can also go in `.env`; see `.env.example`. **Try a copy first**, and
read [what leaves your computer](#what-leaves-your-computer).

| A proposed change | Interview practice |
|---|---|
| ![A diff with Approve and Reject buttons](docs/edit.png) | ![A question, a follow-up and cited feedback](docs/practice.png) |

## Mac app

```sh
./macos/install.sh    # builds Bonnie.app and puts it in /Applications
```

Open Bonnie from Applications or Spotlight. The first time, she asks for your
vault folder and your Gemini key, which goes in your Keychain. She opens in a
Chrome window with no tabs or address bar (your usual browser if you don't have
Chrome), and stops a few seconds after you close it. **Pick a copy of your vault
first**, and read [what leaves your computer](#what-leaves-your-computer).

To change vaults, click the vault's name above the notes list and choose a
folder. That starts a new chat; each vault keeps its own undo history. To change
the key, close her window, wait a few seconds, and run
`open /Applications/Bonnie.app --args --setup`. Errors are logged in
`~/Library/Logs/Bonnie.log`. After changing the code, run the install again;
macOS may then ask again for access to your vault's folder.

The app is built and signed on your own machine. There is no download.

## Design

```mermaid
flowchart LR
    V[("Vault<br>markdown files")] -->|read| I[("Search index<br>SQLite")]
    I -->|search and read tools| C["Chat loop"]
    C <--> M["Gemini"]
    C -->|answer| K["Check citations"] --> U["You"]
    C -->|proposed change| P["Check it, show the diff"] --> U
    U -->|approve| W["Write, keep history"] --> V
```

| Package | Job |
|---|---|
| `internal/vault` | Read and parse notes. The only code that writes them |
| `internal/index` | Full-text index, split by heading |
| `internal/chat` | The model's tools, citation checks, practice |
| `internal/edit` | Check proposals, make diffs, apply, undo |
| `internal/server` | The local web page |
| `internal/gemini` | The one package that talks to Google |
| `internal/eval` | Scoring |

The model sits behind a small interface, so the tests use a fake one and need no
key or network. Plain full-text search did well enough on the scores below that
I didn't add embeddings.

## Commands

```sh
./bonnie index --gaps                       # update the index, list missing notes
./bonnie search hash collisions
./bonnie ask "when is a hash table slow?"   # or just: ask, for a chat
./bonnie serve                              # the web page
./bonnie help                               # everything else
```

Search ranks some headings lower, because they repeat a note's words without
answering anything: "Questions to test myself", "Related" and "How I checked it".
Set `BONNIE_DEMOTE` to use your own list.

## How answers are checked

The model picks what to look up, using three read-only tools: search, read and
list. Every section it reads gets an ID, and it must cite those IDs. The program
turns them into sources and drops any ID the model was never given. An answer
with missing or made-up citations is sent back once, then shown with a warning.
This proves the model read what it cites, not that it understood it.

### Help me learn

Tick **Help me learn** under the web chat to be taught instead of told. Ask
about an idea and Bonnie asks what you think first, then says what you got right
and wrong, with citations, and asks you to use the idea. Say "just tell me" for a
plain answer. It is off until you turn it on.

In this mode she may add an analogy or example of her own, in a box marked **Not
from your notes**. Nothing in that box is checked, so it can be wrong. Her
questions aren't cited either: the program only lets one short line that ends in
a question mark go without sources. When to ask and when to explain is up to the
model, and it won't always get that right.

### Explain it back

In the web chat, say **let me explain** and the idea, then type or talk. Bonnie
checks what you said against your notes and lists what was right, wrong and
missing, with citations. You can also just say how you understand something and
ask her to check. It works for any note, with or without Help me learn. The
judgement is the model's: citations show what it read, not that it judged you
correctly.

## Changes to notes

Ask for a change in `ask` ("add a question about heapify to my Heap note"). The
model can only propose: you see the lines that would change and type `y` or
anything else.

```sh
./bonnie history   # changes you approved
./bonnie undo      # reverse the newest one, or: undo <id>
```

Before a proposal is shown, the program checks that the text being replaced is in
the note exactly once, the note is inside the vault and not excluded, and its
frontmatter still reads. When you approve, it checks the note hasn't changed in
the meantime, records the old and new text in the history, and swaps the file in
one step. Undo refuses if you have edited the note since. The model can't delete
or rename notes; undo removes a note only if you approved creating it.

The history is kept beside the index, outside the vault, and is not safe to
delete if you want to undo. The program never runs git.

## The web page

```sh
./bonnie serve --vault <folder>   # prints the address to open
```

A list of notes, a reader with working `[[links]]`, and the chat. Lookups show
as they happen, and the answer appears once its citations have been checked.
Citations open the section they came from. Each proposed change has its diff,
with Approve and Reject, and Changes lists what you approved, with Undo. Saves
made in Obsidian show up within a few seconds.

**Edit** on a note opens its Markdown to change by hand; Save or ⌘S writes it.
A hand edit is listed in Changes and can be undone like any other. If the note
changed on disk while you were editing, nothing is saved and your text stays on
screen.

Drag the edge between two panels to resize them, or keep dragging to close one;
drag the line it leaves to bring it back. Double-click an edge to reset. In a
narrow window, where the chat sits under the note, only the list's edge drags.

The page follows your computer's light or dark setting. The sun or moon button
beside Bonnie's name switches it, and the page remembers.

Because the page can write to your notes, it listens only on `127.0.0.1`,
refuses requests from other sites, and needs the secret in the printed address,
which changes on every run. Raw HTML in notes is left out and images are not
loaded, so nothing in a note or an answer can run code or fetch from the web.

## Interview practice

The **Practice** tab on the web page takes a topic (everything, a folder or one
note) and asks questions from the notes' `## Questions to test myself` sections.
The program picks them, so nothing is sent until you answer. A question gets at
most one follow-up, then feedback checked against the note, with citations
handled as above. The follow-up must come with a sentence from the note that
answers it: the program checks the sentence is there, and goes straight to
feedback if it isn't. It can't check that the sentence really answers it. The
first answer is marked right, partial or missed on its own, so a weak follow-up
doesn't lower it. Hold the button to talk, then fix the transcript before sending, or just
type. The microphone button in chat works the same way for questions. Questions are read aloud only by voices installed on your computer.
For a less robotic voice on a Mac, download an English Premium or Enhanced one
(System Settings → Accessibility → Spoken Content → System voice → Manage
Voices) and restart Chrome. The page picks it over the default.

A question marked partial or missed comes back the next day, ahead of new
ones. Each time you then get it right, it waits 3 days, then 7, and after that
it is dropped. Questions waiting for a later day are held back unless the topic
has nothing else, and the topic list shows how many are due. Results are kept
per vault beside the undo history, not in the vault. They are matched by the
note's path and the question's wording, so renaming the note or rewording the
question forgets them. The mark is the model's and can be wrong.

After a partial or missed answer, **Add a question about what I missed** asks
Gemini for a narrower self-test question and proposes adding it to the end of
that note's list. It must come with a sentence from the note that answers it,
checked as for follow-ups. The program places it, so nothing else in the note can
change, and it is written only if you approve it.

If a question is too hard, **Give me a hint** nudges you toward the answer
without stating it, up to twice for each question. A hint is shown only if the
note backs it up. A right answer after a hint is still asked again the next day.
**I don't know** shows the answer from your note, with citations, and counts the
question as missed. On a follow-up it goes straight to feedback.

After **I don't know**, or a partial or missed answer, **Say it back** asks the
question again with the feedback hidden. You get feedback on the new answer, but
it doesn't change when the question comes back. Enter sends an answer, and
Shift+Enter starts a new line.

**Save practice as a note** proposes a note of the answers and feedback since
the last one you saved (not what you said back),
in `inbox/` if you have one. It is written only if you approve it. A saved note
is searchable like any other, including anything you got wrong in it.

`bonnie eval --practice` scores those marks on fixed first answers, giving every
follow-up "I'm not sure." On the sample notes:

```sh
./bonnie eval --practice --vault examples/notes examples/practice.json
```

One run got 13 of 14 verdicts right. The miss marked a wrong answer partial. It
judges only the verdict, not the wording of the follow-up or the feedback.

## What leaves your computer

`ask`, `serve` and `eval` with `--answers`, `--edits` or `--practice` send your questions, note names,
search snippets and the sections or notes the model reads to Google. `ask`, `serve` and
`eval --edits` also send the vault's `CLAUDE.md`, if it has one, as writing rules. On Gemini's free tier, Google may use
them to improve its products and people may review them
([terms](https://aistudio.google.com/docs/terms)).
Interview practice sends your note, the questions and your answers to Google, and
your recordings if you use the talk button. The chat's microphone button sends
your recording to Google too. Recordings aren't saved.

Folders in `BONNIE_EXCLUDE` are never indexed, so they can't be sent.

The index is kept in your user config folder (on a
Mac, `~/Library/Application Support/bonnie`) and is safe to delete.

## Measured results

### Search and answers

`bonnie eval` takes a file of questions with the notes that can answer them,
and some the vault doesn't cover. Write one for your vault, using
`examples/questions.json` as a pattern.

```sh
./bonnie eval --vault <folder> questions.json             # search only, stays on your computer
./bonnie eval --vault <folder> --answers questions.json   # also asks Gemini every question
```

Search is scored by where the first section from a right note appears. An answer
is right if it cites a right note, or says so when the notes don't cover the
question. Headings in `ignore_sections`, such as self-test questions, never count.
This doesn't judge the wording of the answer.

These were measured on my own notes (146 of them, 20 questions they cover and 5 they don't),
when each feature was built. My notes and the questions about them aren't in
this repo.

| | Before | After ranking those headings lower |
|---|---|---|
| Right section first | 10 of 20 | 16 of 20 |
| Right section in the top 5 | 17 of 20 | 18 of 20 |

Gemini's answers, one run each:

| | Before | After |
|---|---|---|
| Cited a right note | 19 of 20 | 18 of 20 |
| Said the notes don't cover it | 5 of 5 | 5 of 5 |
| Missing or made-up citations | 0 | 0 |

The answers didn't improve with search. One run can't show whether losing one is
chance or the change. In both misses after the change, Gemini said the notes
don't cover something they do. The same 20 questions were used to choose the
search change, so expect new questions to do somewhat worse.

### Edits

`bonnie eval --edits` takes a file of requested changes and scores the
proposals without saving any.

One run on a copy of my vault got 14 of 15 right: 10 of the 11 requested changes,
and nothing proposed for all 4 requests that shouldn't change anything. The one
miss asked for a self-test question the note already had, so it was a badly
written case. Asking again in `ask` did produce a proposal, which added that
question a second time. The program now warns above the diff when a change would
put a line in the note twice.

### Speech to text

Five sentences, one speaker, recorded once on each route:

| | Chrome, on the computer | Gemini |
|---|---|---|
| "Memoization" | "Memorization" | right |
| "Dijkstra's algorithm" | "The jigstras algorithm" | right |
| "O of E log V" | "an o of e log V" | "O(e log v)" |
| Delay | 0.0 to 0.2 s | 0.9 to 5.1 s |
| Audio goes to | stays on the computer | Google |

I chose Gemini for the technical words. Silent recordings are dropped before
sending, because Gemini made up answers for them.

## Limits

- A citation shows the model read that section, not that it understood it.
  Practice feedback has been wrong while citing correctly.
- The model's replies vary from run to run, and the scores above are single runs.
- It can't delete, rename or move notes.
- Desktop only. Voice needs a browser with a microphone; I tested Chrome.

## Tests

```sh
go vet ./... && go test -race ./...
```

## License

[MIT](LICENSE)
