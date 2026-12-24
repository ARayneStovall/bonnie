# vaultChat

Search an Obsidian vault and ask it questions from the command line. Edits you
approve before they are saved are planned next.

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

## What leaves your computer

`ask` and `eval --answers` send your questions, note names, search snippets and
the sections the model reads to Google. On Gemini's free tier, Google may use
them to improve its products and people may review them
([terms](https://aistudio.google.com/docs/terms)).
Folders in `VAULTCHAT_EXCLUDE` are never indexed, so they can't be sent.

It only reads the vault. The index is kept in your user config folder (on a
Mac, `~/Library/Application Support/vaultchat`) and is safe to delete.

Run the tests with `go test -race ./...`.
