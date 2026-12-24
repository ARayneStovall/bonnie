//go:build !darwin

package main

import (
	"context"
	"errors"
)

func runApp(context.Context, []string) error {
	return errors.New("app works on a Mac only; use bonnie serve")
}
