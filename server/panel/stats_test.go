package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeConsole is a monitor on a folder, with a clock that only moves when the test says so.
type fakeConsole struct {
	*testing.T
	*monitor
	root string
	time time.Duration
}

func newFakeConsole(t *testing.T, files map[string]string) *fakeConsole {
	t.Helper()
	root := fakeRoot(t, files)
	c := &fakeConsole{T: t, root: root}
	c.monitor = newMonitor(System{root: root, probe: closedPorts, thermometer: &thermometer{}, fan: &fanReader{}})
	c.clock = func() time.Duration { return c.time }
	return c
}

func (c *fakeConsole) put(files map[string]string) {
	c.Helper()
	for name, content := range files {
		path := filepath.Join(c.root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			c.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			c.Fatal(err)
		}
	}
}

func (c *fakeConsole) after(wait time.Duration, files map[string]string) Stats {
	c.Helper()
	c.time += wait
	c.put(files)
	c.sample()
	return c.view()
}

func processorLines(busy, idle int) string {
	return fmt.Sprintf("cpu  %d 0 0 %d 0 0 0 0 0 0\ncpu0 %d 0 0 %d 0 0 0 0 0 0\n", busy, idle, busy, idle)
}

func machine() map[string]string {
	return map[string]string{
		"proc/stat":                              processorLines(1000, 1000),
		"proc/meminfo":                           "MemTotal: 1000 kB\nMemAvailable: 400 kB\nSwapTotal: 500 kB\nSwapFree: 100 kB\n",
		"proc/uptime":                            "99999999.5 1\n",
		"proc/self/mountinfo":                    "28 1 8:2 / / rw - ext4 /dev/x rw\n",
		"proc/1/stat":                            statLine(1, "systemd", 10, 1),
		"proc/1/statm":                           "9 5 1\n",
		"sys/dev/block/8:2/stat":                 "0 0 0 0 0 0 0 0\n",
		"sys/class/net/eth0/device/vendor":       "x\n",
		"sys/class/net/eth0/statistics/rx_bytes": "0\n",
		"sys/class/net/eth0/statistics/tx_bytes": "0\n",
		"sys/class/hwmon/hwmon0/temp1_input":     "81000\n",
		"sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq": "1600000\n",
		"sys/devices/system/cpu/cpu1/cpufreq/scaling_cur_freq": "800000\n",
	}
}

func TestTheFirstLookHasNoNumbersAndTheSecondOneDoes(t *testing.T) {
	c := newFakeConsole(t, machine())
	if early := c.view(); early.Now != nil || early.History == nil || len(early.History) != 0 || early.Programs == nil {
		t.Errorf("before measuring: %+v", early)
	}
	first := c.after(0, nil)
	if first.Now != nil || len(first.History) != 0 || first.Cores != nil {
		t.Errorf("after one look: %+v", first)
	}
	c.gpu.count(&fakeChip{busy: 10, idle: 10})
	second := c.after(2*time.Second, map[string]string{
		"proc/stat": processorLines(1050, 1150), "sys/dev/block/8:2/stat": "0 0 4 0 0 0 8 0\n",
		"sys/class/net/eth0/statistics/rx_bytes": "3000\n", "sys/class/net/eth0/statistics/tx_bytes": "500\n",
	})
	want := Point{2, number(25), number(50), number(60), number(81), number(1500), number(250), number(1024), number(2048)}
	got, gotErr := json.Marshal(second.Now)
	wanted, wantErr := json.Marshal(want)
	if string(got) != string(wanted) || gotErr != nil || wantErr != nil || len(second.History) != 1 {
		t.Errorf("now %s\nwant %s", got, wanted)
	}
	if fmt.Sprint(second.Cores) != "[25]" || *second.ClockMHz != 1200 || *second.Swap != (Amount{400 * 1024, 500 * 1024}) || *second.UptimeSeconds != 99999999 {
		t.Errorf("the rest: %+v", second)
	}
	if second.Temperature.Level != LevelLow || second.Memory.Level != LevelGood || second.Disk == nil || second.GPUMemory != nil {
		t.Errorf("levels: %+v %+v %+v", second.Temperature, second.Memory, second.GPUMemory)
	}
}

func TestWhatCannotBeReadIsNullAndNotZero(t *testing.T) {
	c := newFakeConsole(t, nil)
	c.view() // somebody looks, or the programs would not be read
	c.sample()
	raw, err := json.Marshal(c.after(2*time.Second, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cpu", "gpu", "memory", "temperature", "down", "up", "read", "write", "cores", "clock_mhz", "swap", "gpu_memory", "uptime_seconds", "programs"} {
		if !strings.Contains(string(raw), `"`+name+`":null`) {
			t.Errorf("%s should be null in %s", name, raw)
		}
	}
	if !strings.Contains(string(raw), `"history":[{"t":2,`) {
		t.Errorf("the point is not there: %s", raw)
	}
}

func TestAMachineWithoutSwap(t *testing.T) {
	c := newFakeConsole(t, map[string]string{"proc/meminfo": "MemTotal: 1000 kB\nMemAvailable: 400 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n"})
	if got := c.view().Swap; got == nil || *got != (Amount{}) {
		t.Errorf("swap = %v, want zero of zero", got)
	}
	for _, content := range []string{"SwapTotal: 10 kB\n", "SwapTotal: 10 kB\nSwapFree: 20 kB\n", "SwapTotal: x kB\nSwapFree: 1 kB\n"} {
		c.put(map[string]string{"proc/meminfo": content})
		if got := c.view().Swap; got != nil {
			t.Errorf("%q = %v, want nothing", content, got)
		}
	}
}

func TestTheBlocksKeptForRootAreNotInUse(t *testing.T) {
	stat := syscall.Statfs_t{Bsize: 4096, Blocks: 1000, Bfree: 300, Bavail: 250}
	if got, want := diskInUse(stat), (Amount{700 * 4096, 1000 * 4096}); got == nil || *got != want {
		t.Errorf("in use = %v, want %v", got, want)
	}
	for name, broken := range map[string]syscall.Statfs_t{"without blocks": {Bsize: 4096}, "more free than all": {Bsize: 4096, Blocks: 1, Bfree: 2}} {
		if got := diskInUse(broken); got != nil {
			t.Errorf("%s: %v, want nothing", name, got)
		}
	}
}

func TestAReadingThatFailsIsAGapAndTheNextOneIsNot(t *testing.T) {
	c := newFakeConsole(t, machine())
	c.sample()
	c.after(2*time.Second, map[string]string{"proc/stat": processorLines(1100, 1100)})
	if err := os.Remove(filepath.Join(c.root, "proc/stat")); err != nil {
		t.Fatal(err)
	}
	c.after(2*time.Second, map[string]string{"sys/class/hwmon/hwmon0/temp1_input": "broken\n"})
	c.after(2*time.Second, map[string]string{"proc/stat": processorLines(1300, 1100), "sys/class/hwmon/hwmon0/temp1_input": "60000\n"})
	last := c.after(2*time.Second, map[string]string{"proc/stat": processorLines(1400, 1200)})

	var processor, temperature []string
	for _, point := range last.History {
		processor, temperature = append(processor, shown(point.CPU)), append(temperature, shown(point.Temperature))
	}
	// The first good reading after the gap has nothing to be compared with.
	if got := strings.Join(processor, " "); got != "50 nothing nothing 50" {
		t.Errorf("processor = %s", got)
	}
	if got := strings.Join(temperature, " "); got != "81 nothing 60 60" {
		t.Errorf("temperature = %s", got)
	}
}

func TestTheHistoryHasFiveMinutesAndAnswersDoNotChange(t *testing.T) {
	c := newFakeConsole(t, nil)
	c.sample()
	early := c.after(2*time.Second, nil)
	for range 400 {
		c.after(2*time.Second, nil)
	}
	last := c.view()
	if len(last.History) != historyMax || last.History[0].T != last.At-historySpan.Seconds() {
		t.Errorf("%d points since %v, at %v", len(last.History), last.History[0].T, last.At)
	}
	if len(early.History) != 1 || early.History[0].T != 2 {
		t.Errorf("an old answer changed: %v", early.History)
	}
}

func TestAnOldMeasureIsNotNow(t *testing.T) {
	c := newFakeConsole(t, machine())
	c.sample()
	c.after(2*time.Second, map[string]string{"proc/stat": processorLines(1100, 1100)})
	c.time += freshFor
	if got := c.view(); got.Now == nil {
		t.Error("a measure of six seconds ago should still count")
	}
	c.time += time.Second
	if got := c.view(); got.Now != nil || got.Cores != nil || got.Memory != nil || got.Temperature != nil || len(got.History) != 1 {
		t.Errorf("old numbers are shown as if they were live: %+v", got)
	}
}

func TestProgramsAreOnlyReadWhileSomebodyLooks(t *testing.T) {
	c := newFakeConsole(t, machine())
	step := func(wait time.Duration, ticks int) {
		c.time += wait
		c.put(map[string]string{"proc/stat": processorLines(1000+ticks, 1000), "proc/1/stat": statLine(1, "systemd", ticks, 1)})
		c.sample()
	}
	step(0, 0)
	step(2*time.Second, 100)
	if c.processes != nil {
		t.Error("it went through the processes and nobody was looking")
	}
	if got := c.view().Programs; got == nil || len(got) != 0 {
		t.Errorf("when somebody arrives = %v, want an empty list", got)
	}
	step(2*time.Second, 200)
	if got := c.view().Programs; got == nil || len(got) != 0 {
		t.Errorf("after one look = %v, want an empty list", got)
	}
	step(2*time.Second, 300)
	if got := c.view().Programs; len(got) != 1 || got[0].Name != "systemd" || got[0].CPU != 100 {
		t.Errorf("after two looks = %v", got)
	}
	step(lookingAfter, 400)
	if c.processes != nil {
		t.Error("it still goes through the processes, and nobody looks any more")
	}
	if got := c.view().Programs; got == nil || len(got) != 0 {
		t.Errorf("when somebody comes back = %v, want an empty list and not the old one", got)
	}
}

func TestHiddenProcessesAreNotAvailable(t *testing.T) {
	c := newFakeConsole(t, machine())
	if err := os.RemoveAll(filepath.Join(c.root, "proc/1")); err != nil {
		t.Fatal(err)
	}
	c.view()
	c.sample()
	if got := c.after(2*time.Second, nil).Programs; got != nil {
		t.Errorf("programs = %v, want nothing", got)
	}
}

func TestAGuestCanSeeTheStatistics(t *testing.T) {
	p := newTestPanel(t)
	leaveCode(t, p.auth, temporaryLine(chatCode, 160))
	guest := map[string]string{"Cookie": cookieOf(p.enter(chatCode))}
	for _, path := range []string{"/stats", "/api/stats", "/assets/stats.js"} {
		p.want("a guest: "+path, p.send("GET", path, "", guest), http.StatusOK)
	}
	p.want("nothing here takes orders", p.send("POST", "/api/stats", "{}", p.actionHeaders()), http.StatusNotFound)
	p.clock.advance(temporaryLife + time.Second)
	p.want("a guest whose time is over", p.send("GET", "/api/stats", "", guest), http.StatusUnauthorized)
}

func TestTheStatisticsPageSpeaksBothLanguages(t *testing.T) {
	p := newTestPanel(t)
	for language, words := range map[string][]string{
		"en": {`<html lang="en">`, "<h1>Statistics</h1>", "Back to the panel", "<span>Space in use</span>", `"notAvailable":"Not available"`},
		"es": {`<html lang="es">`, "<h1>Estadísticas</h1>", "Volver al panel", "<span>Espacio ocupado</span>", `"notAvailable":"No disponible"`},
	} {
		headers := map[string]string{"Accept-Language": language, "Cookie": p.cookie()}
		for path, wanted := range map[string][]string{"/stats": words, "/": {`<a class="button" href="/stats">`}} {
			body, err := io.ReadAll(p.send("GET", path, "", headers).Body)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range wanted {
				if !strings.Contains(string(body), want) {
					t.Errorf("%s in %s does not have %q", path, language, want)
				}
			}
			// The policy of the panel would refuse them without a word.
			if strings.Contains(string(body), "style=") || strings.Contains(string(body), "onclick=") {
				t.Errorf("%s has styles or orders of its own inside", path)
			}
		}
	}
}

// The panel may only ask the graphics chip, and only where there is a group for it.
func TestTheUnitOpensNothingButTheGraphics(t *testing.T) {
	read := func(name string) string {
		raw, err := os.ReadFile("../files/etc/systemd/system/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if unit := read("ps4-panel.service.in"); !strings.Contains(unit, "\nPrivateDevices=yes\n") || strings.Contains(unit, "DeviceAllow") {
		t.Error("without the addition, the panel should have no devices")
	}
	var orders []string
	for line := range strings.Lines(read("ps4-panel.service.d/graphics.conf")) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			orders = append(orders, line)
		}
	}
	if got, want := strings.Join(orders, " "), "[Service] SupplementaryGroups=render PrivateDevices=no DevicePolicy=closed DeviceAllow=char-drm r"; got != want {
		t.Errorf("the addition says\n%s\nwant\n%s", got, want)
	}
}

func BenchmarkSampleWithSomebodyLooking(b *testing.B) {
	root := b.TempDir()
	files := machine()
	for i := range 250 {
		files[fmt.Sprintf("proc/%d/stat", i+1)], files[fmt.Sprintf("proc/%d/statm", i+1)] = statLine(i+1, fmt.Sprintf("p%d", i/3), i, 1), "9 5 1 0 0 0 0\n"
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	m := newMonitor(System{root: root, thermometer: &thermometer{}, fan: &fanReader{}})
	for b.Loop() {
		m.view()
		m.sample()
	}
}
