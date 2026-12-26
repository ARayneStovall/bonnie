package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// The Keychain item that holds the Gemini key.
const keyService, keyAccount = "bonnie", "gemini-api-key"

// runApp opens Bonnie's window, starting a server for it in the background if
// none is up. Problems are shown in a dialog, since there may be no terminal.
func runApp(ctx context.Context, args []string) error {
	setup, serving, err := appFlags(args)
	if err != nil {
		return err
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	if serving {
		return appServer(ctx, os.Stdout, dir, func(ctx context.Context) (string, error) {
			return pickFolder(ctx, "Choose another vault. Bonnie will start a new chat.")
		})
	}
	err = openApp(ctx, dir, setup)
	if errors.Is(err, errCancelled) {
		return nil
	}
	if err != nil {
		dialog(ctx, `display dialog (item 1 of argv) with title "Bonnie" buttons {"OK"} default button 1 with icon caution`, err.Error())
	}
	return err
}

func openApp(ctx context.Context, dir string, setup bool) error {
	if address := running(ctx, dir); address != "" {
		if setup {
			return errors.New("close Bonnie's window, wait a few seconds, then set up again")
		}
		return openWindow(address)
	}
	if err := chooseVault(ctx, dir, setup); err != nil {
		return err
	}
	if err := findKey(ctx, setup); err != nil {
		return err
	}
	address, err := startServer(ctx, dir)
	if err != nil {
		return err
	}
	return openWindow(address)
}

func chooseVault(ctx context.Context, dir string, again bool) error {
	config, err := loadSettings(dir)
	if err != nil {
		return err
	}
	if info, err := os.Stat(config.Vault); !again && config.Vault != "" && err == nil && info.IsDir() {
		return nil
	}
	chosen, err := pickFolder(ctx, "Choose the Obsidian vault for Bonnie")
	if err != nil {
		return err
	}
	config.Vault = filepath.Clean(chosen)
	return saveSettings(dir, config)
}

func pickFolder(ctx context.Context, prompt string) (string, error) {
	return dialog(ctx, `POSIX path of (choose folder with prompt (item 1 of argv))`, prompt)
}

// findKey puts the Gemini key in the environment, which the server inherits.
func findKey(ctx context.Context, again bool) error {
	if !again {
		if os.Getenv("GEMINI_API_KEY") != "" {
			return nil
		}
		if key, err := readKey(ctx, keyService); err == nil {
			return os.Setenv("GEMINI_API_KEY", key)
		}
	}
	key, err := dialog(ctx, `text returned of (display dialog "Paste your Gemini API key. It is kept in your Keychain." with title "Bonnie" default answer "" with hidden answer)`)
	if err != nil {
		return err
	}
	key = strings.TrimSpace(key)
	if !apiKey.MatchString(key) {
		return errors.New("that doesn't look like a Gemini API key; open Bonnie again to retry")
	}
	if err := saveKey(ctx, keyService, key); err != nil {
		return err
	}
	return os.Setenv("GEMINI_API_KEY", key)
}

func readKey(ctx context.Context, service string) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", service, "-a", keyAccount, "-w").Output()
	return strings.TrimSpace(string(out)), err
}

// saveKey gives the command to security on its input, so that the key never
// shows in the list of running programs. The caller has checked the key.
func saveKey(ctx context.Context, service, key string) error {
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n", service, keyAccount, key))
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("save the key in the Keychain: %w", err)
	}
	// security -i can succeed although its command failed.
	if saved, err := readKey(ctx, service); err != nil || saved != key {
		return errors.New("the key wasn't saved in the Keychain")
	}
	return nil
}

// dialog runs one AppleScript expression. Text for it goes in as arguments,
// never into the script.
func dialog(ctx context.Context, script string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", append([]string{
		"-e", "on run argv", "-e", "activate", "-e", script, "-e", "end run"}, args...)...)
	var problem strings.Builder
	cmd.Stderr = &problem
	out, err := cmd.Output()
	if err != nil {
		if strings.Contains(problem.String(), "-128") {
			return "", errCancelled
		}
		return "", fmt.Errorf("show a dialog: %s", strings.TrimSpace(problem.String()))
	}
	return strings.TrimRight(string(out), "\n"), nil
}

// startServer runs this program again as a server that outlives it, and waits
// for the server to answer.
func startServer(ctx context.Context, dir string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	logFile := filepath.Join(home, "Library", "Logs", "Bonnie.log")
	log, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer log.Close()
	cmd := exec.Command(exe, "app", "--serve")
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	// Long, because macOS may stop to ask whether Bonnie can read the folder.
	deadline := time.After(2 * time.Minute)
	for {
		if address := running(ctx, dir); address != "" {
			return address, nil
		}
		select {
		case <-exited:
			said, _ := os.ReadFile(logFile)
			return "", fmt.Errorf("Bonnie couldn't start.\n\n%s", strings.TrimSpace(string(said)))
		case <-deadline:
			cmd.Process.Kill()
			return "", fmt.Errorf("Bonnie didn't start in time. See %s", logFile)
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// openWindow shows the page in a Chrome window without tabs or an address bar,
// or in the usual browser if there is no Chrome.
func openWindow(address string) error {
	if exec.Command("/usr/bin/open", "-na", "Google Chrome", "--args", "--app="+address).Run() == nil {
		return nil
	}
	return exec.Command("/usr/bin/open", address).Run()
}
