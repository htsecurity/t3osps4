package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func statLine(number int, name string, ticks, started int) string {
	return fmt.Sprintf("%d (%s) S 1 1 1 0 -1 4194560 10 20 0 0 %d 0 0 0 20 0 1 0 %d 1000 500 18446744073709551615\n", number, name, ticks, started)
}

func TestProcessesHaveANameAndNumbersAndNothingElse(t *testing.T) {
	const secret = "sk-secret-in-the-command-line"
	files := map[string]string{
		"1/stat": statLine(1, "systemd", 10, 1), "1/statm": "900 300 100 1 0 1 0\n",
		"20/stat": statLine(20, "a (strange) name", 30, 5), "20/statm": "900 50 80 1 0 1 0\n",
		"21/stat": statLine(21, "two\nlines) S 9", 40, 6), "21/statm": "0 0 0 0 0 0 0\n",
		"22/stat": statLine(22, "bad\xff\x1b[31m", 1, 7), "22/statm": "1 1 1 1 1 1 1\n",
		"23/stat": statLine(23, "", 1, 7), "23/statm": "1 1 1 1 1 1 1\n",
		// These have ended, or are not processes.
		"30/statm": "1 1 1 1 1 1 1\n", "31/stat": statLine(31, "gone", 1, 1), "32/stat": "32 (cut) S 1", "32/statm": "1 1 1\n",
		"33/stat": "", "33/statm": "1 1 1\n", "34/stat": statLine(34, "no memory", 1, 1), "34/statm": "1\n",
		"self/stat": statLine(9, "self", 1, 1), "self/statm": "1 1 1\n", "uptime": "1 1\n",
	}
	for _, number := range []string{"1", "20", "21"} {
		files[number+"/cmdline"] = "program\x00--key=" + secret + "\x00"
		files[number+"/environ"] = "KEY=" + secret + "\x00"
	}
	page := uint64(os.Getpagesize())
	want := map[string]process{
		"1": {"systemd", 10, 1, 200 * page}, "20": {"a (strange) name", 30, 5, 0}, "21": {"two?lines) S 9", 40, 6, 0},
		"22": {"bad�?[31m", 1, 7, 0}, "23": {"?", 1, 7, 0},
	}
	got := readProcesses(fakeRoot(t, files))
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("processes:\n%q\nwant\n%q", fmt.Sprint(got), fmt.Sprint(want))
	}
	if strings.Contains(fmt.Sprint(got), secret) {
		t.Error("something of the command line is there")
	}
}

// With the option "hidepid" a user sees only their own processes, or sees the folders and cannot open them.
func TestHiddenProcessesAreNotAShortList(t *testing.T) {
	root := fakeRoot(t, map[string]string{"70/stat": statLine(70, "ps4-panel", 1, 1), "70/statm": "9 9 1\n"})
	if got := readProcesses(root); got != nil {
		t.Errorf("only its own process = %v, want nothing", got)
	}
	if err := os.Mkdir(filepath.Join(root, "1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := readProcesses(root); got != nil {
		t.Errorf("a folder that cannot be opened = %v, want nothing", got)
	}
	if got := readProcesses(filepath.Join(t.TempDir(), "missing")); got != nil {
		t.Errorf("without /proc = %v, want nothing", got)
	}
}

func TestTopPrograms(t *testing.T) {
	before := map[string]process{
		"1": {"systemd", 100, 1, 10}, "2": {"node", 100, 5, 10}, "3": {"node", 100, 5, 10}, "4": {"old", 900, 5, 10}, "5": {"ended", 900, 5, 10}, "6": {"back", 900, 5, 10},
	}
	after := map[string]process{
		"1": {"systemd", 100, 1, 11}, "2": {"node", 110, 5, 20}, "3": {"node", 130, 5, 30},
		"4": {"old", 20, 77, 5},   // another process with the same number and name
		"6": {"back", 800, 5, 1},  // a counter that went back
		"7": {"new", 50, 80, 999}, // it began in between
	}
	want := []Program{{"new", 25, 999, 1}, {"node", 20, 50, 2}, {"old", 10, 5, 1}, {"back", 0, 1, 1}, {"systemd", 0, 11, 1}}
	if got := topPrograms(before, after, 200); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("programs = %v\nwant       %v", got, want)
	}
	if got := topPrograms(nil, map[string]process{"1": {"greedy", 500, 1, 1}}, 100); got[0].CPU != 100 {
		t.Errorf("more than the whole processor: %v", got)
	}
}

func TestTheListHasTheFirstOnesOfBothOrders(t *testing.T) {
	after := map[string]process{}
	for i := range 40 {
		after[fmt.Sprint(i+1)] = process{fmt.Sprintf("p%02d", i), uint64(i), 1, uint64(40 - i)}
	}
	got := topPrograms(nil, after, 100)
	if len(got) != 2*programsShown || got[0].Name != "p39" || got[len(got)-1].Name != "p00" {
		t.Errorf("%d programs: %v", len(got), got)
	}
}
