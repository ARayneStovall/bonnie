# vaultChat

Search an Obsidian vault, ask it questions and have it suggest edits, from the
command line. Nothing is changed until you approve it.

```sh
go build ./cmd/vaultchat
export VAULTCHAT_VAULT=/path/to/vault
./vaultchat index --gaps
./vaultchat search hash collisions
./vaultchat ask "when is a hash table slow?"   # or just: ask, for a chat
```

`ask` needs a `GEMINI_API_KEY`. Settings can go in `.env`; see `.env.example`.

Search ranks some headings lower, because they repeat a note's words without
answering anything: "Questions to test myself", "Related" and "How I checked it".
Set `VAULTCHAT_DEMOTE` to use your own list.

## How answers are checked

The model picks what to look up, using three read-only tools: search, read and
list. Every section it reads gets an ID, and it must cite those IDs. The program
turns them into sources and drops any ID the model was never given. An answer
with missing or made-up citations is sent back once, then shown with a warning.
This proves the model read what it cites, not that it understood it.

## Scoring

`eval/questions.json` holds questions with the notes that can answer them, and
some the vault doesn't cover. They are written for one particular vault, so
write your own for yours.

```sh
./vaultchat eval             # search only, nothing leaves your computer
./vaultchat eval --answers   # also asks Gemini every question
```

Search is scored by where the first section from a right note appears. An answer
is right if it cites a right note, or says so when the notes don't cover the
question. Headings in `ignore_sections`, such as self-test questions, never count.
This doesn't judge the wording of the answer.

On my notes (146 of them, 20 questions they cover and 5 they don't):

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

## Edits

Ask for a change in `ask` ("add a question about heapify to my Heap note"). The
model can only propose: you see the lines that would change and type `y` or
anything else.

```sh
./vaultchat history   # changes you approved
./vaultchat undo      # reverse the newest one, or: undo <id>
```

Before a proposal is shown, the program checks that the text being replaced is in
the note exactly once, the note is inside the vault and not excluded, and its
frontmatter still reads. When you approve, it checks the note hasn't changed in
the meantime, records the old and new text in the history, and swaps the file in
one step. Undo refuses if you have edited the note since. The model can't delete
or rename notes; undo removes a note only if you approved creating it.

The history is kept beside the index, outside the vault, and is not safe to
delete if you want to undo. The program never runs git.

`./vaultchat eval --edits` scores the proposals for the requests in
`eval/edits.json` without saving any.

One run on a copy of my vault got 14 of 15 right: 10 of the 11 requested changes,
and nothing proposed for all 4 requests that shouldn't change anything. The one
miss asked for a self-test question the note already had, so it was a badly
written case. Asking again in `ask` did produce a proposal, which added that
question a second time. The program now warns above the diff when a change would
put a line in the note twice.

## The web page

```sh
./vaultchat serve --vault <folder>   # prints the address to open
```

A list of notes, a reader with working `[[links]]`, and the chat. Lookups show
as they happen, and the answer appears once its citations have been checked.
Citations open the section they came from. Each proposed change has its diff,
with Approve and Reject, and Changes lists what you approved, with Undo. Saves
made in Obsidian show up within a few seconds.

Because the page can write to your notes, it listens only on `127.0.0.1`,
refuses requests from other sites, and needs the secret in the printed address,
which changes on every run. Raw HTML in notes is left out and images are not
loaded, so nothing in a note or an answer can run code or fetch from the web.

## Interview practice

**Practice interview** on the web page takes a topic (everything, a folder or one
note) and asks questions from the notes' `## Questions to test myself` sections.
The program picks them, so nothing is sent until you answer. Each question gets
one follow-up, then feedback checked against the note, with citations handled as
above. Hold the button to talk, then fix the transcript before sending, or just
type. Questions are read aloud only by voices installed on your computer.

**Save practice as a note** proposes a note of your answers and the feedback,
in `inbox/` if you have one. It is written only if you approve it. A saved note
is searchable like any other, including anything you got wrong in it.

Speech goes to Gemini because Chrome's on-device recognition, tried on the same
sentences, was faster and private but heard "Memorization" for "Memoization" and
"The jigstras algorithm" for "Dijkstra's algorithm". Silent recordings are dropped
before sending, because Gemini made up answers for them.

## What leaves your computer

`ask`, `serve`, `eval --answers` and `eval --edits` send your questions, note names,
search snippets and the sections or notes the model reads to Google. `ask`, `serve` and
`eval --edits` also send the vault's `CLAUDE.md`, if it has one, as writing rules. On Gemini's free tier, Google may use
them to improve its products and people may review them
([terms](https://aistudio.google.com/docs/terms)).
Interview practice sends your note, the questions and your answers to Google, and
your recordings if you use the talk button. Recordings aren't saved.

Folders in `VAULTCHAT_EXCLUDE` are never indexed, so they can't be sent.

The index is kept in your user config folder (on a
Mac, `~/Library/Application Support/vaultchat`) and is safe to delete.

Run the tests with `go test -race ./...`.
