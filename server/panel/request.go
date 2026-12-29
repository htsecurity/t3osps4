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

// writeRequest leaves the action in path. The root unit takes it from there.
func writeRequest(path string, action Action) error {
	if !action.valid() {
		return errUnknownAction
	}
	if err := replaceFile(path, []byte(string(action)+"\n")); err != nil {
		return fmt.Errorf("request file: %w", err)
	}
	return nil
}

// replaceFile writes with a rename, so nobody ever reads half a file, not even after a power cut.
// Only the user of the panel can read it, and root.
func replaceFile(path string, content []byte) (err error) {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(temp.Name()))
		}
	}()
	_, writeErr := temp.Write(content)
	if err = errors.Join(writeErr, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
