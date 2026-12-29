package main

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const programsShown = 8

// Fields of /proc/PID/stat after the name, which is the second one.
const (
	statUserTime   = 11
	statSystemTime = 12
	statStarted    = 19
	statFields     = 20
)

// Program is what all the processes with the same name use together.
type Program struct {
	Name   string  `json:"name"`
	CPU    float64 `json:"cpu"`    // share of the whole processor, all cores together
	Memory uint64  `json:"memory"` // of their own, without what they share with others
	Count  int     `json:"count"`
}

// process has a name and three numbers. Its command line is never read: it can carry a key.
type process struct {
	name    string
	ticks   uint64 // of the processor, since it began
	started uint64 // tells it from a later one that got the same number
	memory  uint64
}

// readProcesses returns nil when the service may not see the processes of others (ProtectProc=invisible
// in its unit): a list with only the panel in it would look like an answer.
func readProcesses(folder string) map[string]process {
	numbers, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	all := map[string]process{}
	for _, entry := range numbers {
		if name := entry.Name(); name[0] >= '1' && name[0] <= '9' {
			if one, ok := readProcess(filepath.Join(folder, name)); ok {
				all[name] = one
			}
		}
	}
	if _, found := all["1"]; !found {
		return nil
	}
	return all
}

// readProcess is false for a process that has ended meanwhile, which is normal.
func readProcess(folder string) (process, bool) {
	stat, err := os.ReadFile(filepath.Join(folder, "stat"))
	if err != nil {
		return process{}, false
	}
	// "41 (a (strange) name) S 1 ...": a name can have spaces, brackets and even new lines.
	number, rest, found := strings.Cut(string(stat), "(")
	end := strings.LastIndexByte(rest, ')')
	if !found || end < 0 || number == "" {
		return process{}, false
	}
	fields := strings.Fields(rest[end+1:])
	if len(fields) < statFields {
		return process{}, false
	}
	user, userErr := strconv.ParseUint(fields[statUserTime], 10, 63)
	system, systemErr := strconv.ParseUint(fields[statSystemTime], 10, 63)
	started, startedErr := strconv.ParseUint(fields[statStarted], 10, 64)
	memory, memoryOK := readOwnMemory(filepath.Join(folder, "statm"))
	if userErr != nil || systemErr != nil || startedErr != nil || !memoryOK {
		return process{}, false
	}
	return process{cleanName(rest[:end]), user + system, started, memory}, true
}

func readOwnMemory(path string) (uint64, bool) {
	raw, err := os.ReadFile(path)
	fields := strings.Fields(string(raw))
	if err != nil || len(fields) < 3 {
		return 0, false
	}
	resident, residentErr := strconv.ParseUint(fields[1], 10, 48)
	shared, sharedErr := strconv.ParseUint(fields[2], 10, 48)
	if residentErr != nil || sharedErr != nil {
		return 0, false
	}
	if shared > resident {
		return 0, true
	}
	return (resident - shared) * uint64(os.Getpagesize()), true
}

// cleanName leaves only what can be seen: a program chooses its own name, and can put anything in it.
func cleanName(name string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, name)
	if strings.TrimSpace(clean) == "" {
		return "?"
	}
	return clean
}

// topPrograms compares two looks. ticks is what the whole processor counted between them.
func topPrograms(before, after map[string]process, ticks uint64) []Program {
	groups := map[string]Program{}
	for number, now := range after {
		used := now.ticks // all of it is new for one that began after the first look
		if then, was := before[number]; was && then.started == now.started {
			used = 0
			if now.ticks > then.ticks {
				used = now.ticks - then.ticks
			}
		}
		group := groups[now.name]
		groups[now.name] = Program{
			Name:   now.name,
			CPU:    group.CPU + 100*float64(used)/float64(ticks),
			Memory: group.Memory + now.memory,
			Count:  group.Count + 1,
		}
	}
	top := map[string]Program{}
	for _, order := range []func(a, b Program) int{
		func(a, b Program) int { return cmp.Compare(b.CPU, a.CPU) },
		func(a, b Program) int { return cmp.Compare(b.Memory, a.Memory) },
	} {
		sorted := slices.SortedFunc(maps.Values(groups), func(a, b Program) int { return cmp.Or(order(a, b), cmp.Compare(a.Name, b.Name)) })
		for _, one := range sorted[:min(programsShown, len(sorted))] {
			one.CPU = oneDecimal(min(100, one.CPU))
			top[one.Name] = one
		}
	}
	return slices.SortedFunc(maps.Values(top), func(a, b Program) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(b.Memory, a.Memory), cmp.Compare(a.Name, b.Name))
	})
}
