//go:build js

package main

import (
	"context"
	"errors"
)

func runTUI(TrackerPlayer, int, context.Context) error {
	return errors.New("-tui is only available in a native terminal")
}
