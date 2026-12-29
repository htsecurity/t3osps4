package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Action is one of the words that the root unit accepts. The panel runs nothing itself.
type Action string

const (
	ActionPlayStation Action = "playstation"
	ActionPowerOff    Action = "poweroff"
	ActionRestart     Action = "restart"
)

// The light and the fan take one word each: "light-blue", "fan-cool".
const (
	lightPrefix = "light-"
	fanPrefix   = "fan-"
)

var (
	lightWords = []string{"off", "blue", "white", "orange", "purple"}
	fanWords   = []string{"normal", "cool", "max"}
)

var errUnknownAction = errors.New("unknown action")

func (a Action) valid() bool {
	switch a {
	case ActionPlayStation, ActionPowerOff, ActionRestart:
		return true
	}
	if word, isLight := strings.CutPrefix(string(a), lightPrefix); isLight {
		return slices.Contains(lightWords, word)
	}
	if word, isFan := strings.CutPrefix(string(a), fanPrefix); isFan {
		return slices.Contains(fanWords, word)
	}
	return false
}

// writeRequest leaves the action in path with a rename, so the reader never sees half a word.
func writeRequest(path string, action Action) (err error) {
	if !action.valid() {
		return errUnknownAction
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".request-*")
	if err != nil {
		return fmt.Errorf("request file: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(temp.Name()))
		}
	}()
	_, writeErr := temp.WriteString(string(action) + "\n")
	if err = errors.Join(writeErr, temp.Close()); err != nil {
		return fmt.Errorf("request file: %w", err)
	}
	if err = os.Rename(temp.Name(), path); err != nil {
		return fmt.Errorf("request file: %w", err)
	}
	return nil
}
