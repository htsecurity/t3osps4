package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"io"
	"os"
	"strconv"
	"strings"
)

const (
	temporaryMaxSeconds = 15 * 60 // more than what ps4-code gives: anything longer is a broken file
	temporaryFileBytes  = 128
)

// temporaryCode is the code of a few minutes that ps4-code makes for a chat, where the code
// of the house must not be written. The file has its hash and the second it ends, counted
// since the machine started: the clock of this console jumps when it gets network, and a code
// that was over could come back. Only root can write the file, so nobody can ask for a code
// through the network. The zero value matches nothing.
type temporaryCode struct {
	file   string
	uptime func() *int64
}

func (c temporaryCode) matches(hash [sha256.Size]byte) bool {
	if c.file == "" || c.uptime == nil {
		return false
	}
	file, err := os.Open(c.file)
	if err != nil {
		return false // none has been made
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, temporaryFileBytes))
	if err != nil {
		return false
	}
	fields := strings.Fields(string(raw))
	if len(fields) != 2 {
		return false
	}
	saved, err := hex.DecodeString(fields[0])
	if err != nil {
		return false
	}
	end, err := strconv.ParseInt(fields[1], 10, 64)
	now := c.uptime()
	if err != nil || now == nil || end <= *now || end > *now+temporaryMaxSeconds {
		return false
	}
	return subtle.ConstantTimeCompare(hash[:], saved) == 1
}
