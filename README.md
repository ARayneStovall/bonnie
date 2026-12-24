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

## How answers are checked

The model picks what to look up, using three read-only tools: search, read and
list. Every section it reads gets an ID, and it must cite those IDs. The program
turns them into sources and drops any ID the model was never given. An answer
with missing or made-up citations is sent back once, then shown with a warning.
This proves the model read what it cites, not that it understood it.

## What leaves your computer

`ask` sends your question, note names, search snippets and the sections the
model reads to Google. On Gemini's free tier, Google may use them to improve its
products and people may review them ([terms](https://aistudio.google.com/docs/terms)).
Folders in `VAULTCHAT_EXCLUDE` are never indexed, so they can't be sent.

It only reads the vault. The index is kept in your user config folder (on a
Mac, `~/Library/Application Support/vaultchat`) and is safe to delete.

Run the tests with `go test -race ./...`.
