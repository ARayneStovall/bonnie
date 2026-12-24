# vaultChat

Search an Obsidian vault from the command line. Chat with the notes, and edits
you approve before they are saved, are planned next.

```sh
go build ./cmd/vaultchat
export VAULTCHAT_VAULT=/path/to/vault
./vaultchat index --gaps
./vaultchat search hash collisions
```

It only reads the vault. The index is kept in your user config folder (on a
Mac, `~/Library/Application Support/vaultchat`) and is safe to delete.

Run the tests with `go test -race ./...`.
