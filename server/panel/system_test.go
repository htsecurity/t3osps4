package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func fakeRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func closedPorts(int) bool { return false }

func TestStatusReadsTheFakeMachine(t *testing.T) {
	root := fakeRoot(t, map[string]string{
		"proc/uptime":                                "11532.48 88000.10\n",
		"proc/meminfo":                               "MemTotal:        8000000 kB\nMemFree:          100000 kB\nMemAvailable:    1000000 kB\nBuffers: 1 kB\n",
		"sys/class/hwmon/hwmon0/temp1_input":         "61500\n",
		"sys/class/hwmon/hwmon1/temp1_input":         "72250\n",
		"sys/class/hwmon/hwmon1/temp2_input":         "-128000\n",
		"sys/class/hwmon/hwmon1/temp3_input":         "255000\n",
		"sys/class/hwmon/hwmon1/temp4_input":         "broken\n",
		"sys/class/hwmon/hwmon1/temp1_crit":          "99000\n",
		"sys/class/hwmon/hwmon1/name":                "k10temp\n",
		"sys/class/hwmon/hwmon4/name":                "ps4_fan\n",
		"sys/class/hwmon/hwmon4/temp1_crit":          "68000\n",
		"sys/class/leds/ps4:white:status/brightness": "0\n",
		"var/lib/ps4-server/light":                   "off\n",
		"var/lib/ps4-server/fan":                     "cool\n",
		"run/ps4-server/root-disk":                   "internal\n",
	})
	system := System{
		thermometer: &thermometer{},
		fan:         &fanReader{},
		root:        root,
		instance:    "abc",
		probe:       func(port int) bool { return port == portJellyfin || port == portT3Code },
	}

	got := system.status()

	if got.UptimeSeconds == nil || *got.UptimeSeconds != 11532 {
		t.Errorf("uptime = %v", got.UptimeSeconds)
	}
	if want := (Usage{Free: 1000000 * 1024, Total: 8000000 * 1024, Level: LevelLow}); got.Memory == nil || *got.Memory != want {
		t.Errorf("memory = %+v, want %+v", got.Memory, want)
	}
	if want := (Temperature{Celsius: 72.25, Level: LevelGood}); got.Temperature == nil || *got.Temperature != want {
		t.Errorf("temperature = %+v, want %+v", got.Temperature, want)
	}
	if got.Disk == nil || got.Disk.Total == 0 || got.Disk.Free > got.Disk.Total {
		t.Errorf("disk = %+v", got.Disk)
	}
	if got.RootDisk == nil || *got.RootDisk != "internal" || got.Instance != "abc" {
		t.Errorf("root disk = %v, instance = %q", got.RootDisk, got.Instance)
	}
	if got.Light == nil || *got.Light != "off" || !got.LightDriver {
		t.Errorf("light = %v, driver = %v", got.Light, got.LightDriver)
	}
	if got.Fan == nil || got.Fan.Mode == nil || *got.Fan.Mode != "cool" || got.Fan.Target != 68 {
		t.Errorf("fan = %+v", got.Fan)
	}
	if want := (Services{Jellyfin: true, T3Code: true}); got.Services != want {
		t.Errorf("services = %+v, want %+v", got.Services, want)
	}
}

func TestStatusWithNothingToReadIsNullAndNotZero(t *testing.T) {
	root := t.TempDir()
	system := System{root: filepath.Join(root, "missing"), probe: closedPorts, thermometer: &thermometer{}, fan: &fanReader{}}

	raw, err := json.Marshal(system.status())
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"uptime_seconds", "memory", "disk", "temperature", "root_disk", "light", "fan"} {
		if !strings.Contains(string(raw), `"`+field+`":null`) {
			t.Errorf("%s should be null in %s", field, raw)
		}
	}
	if !strings.Contains(string(raw), `"light_driver":false`) {
		t.Errorf("unexpected defaults in %s", raw)
	}
}

func TestBrokenProcFilesAreIgnored(t *testing.T) {
	for _, content := range []string{"", "\n", "abc", "-5 1", "NaN 1", "+Inf 1"} {
		root := fakeRoot(t, map[string]string{"uptime": content})
		if got := readUptime(filepath.Join(root, "uptime")); got != nil {
			t.Errorf("uptime %q = %d, want nil", content, *got)
		}
	}
	for _, content := range []string{
		"", "garbage", "MemTotal: 100 kB\n", "MemAvailable: 100 kB\n",
		"MemTotal: 0 kB\nMemAvailable: 0 kB\n", "MemTotal: 10 kB\nMemAvailable: 20 kB\n",
		"MemTotal: x kB\nMemAvailable: 1 kB\n",
	} {
		root := fakeRoot(t, map[string]string{"meminfo": content})
		if got := readMemory(filepath.Join(root, "meminfo")); got != nil {
			t.Errorf("meminfo %q = %+v, want nil", content, *got)
		}
	}
}

func TestLevels(t *testing.T) {
	check := func(name string, got, want Level) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	check("disk 5 GB", diskLevel(diskLowBytes), LevelGood)
	check("disk just under 5 GB", diskLevel(diskLowBytes-1), LevelLow)
	check("disk just under 1 GB", diskLevel(diskBadBytes-1), LevelBad)
	check("memory 15 %", memoryLevel(15, 100), LevelGood)
	check("memory 14 %", memoryLevel(14, 100), LevelLow)
	check("memory 4 %", memoryLevel(4, 100), LevelBad)
	check("79.9 degrees", temperatureLevel(79.9), LevelGood)
	check("80 degrees", temperatureLevel(80), LevelLow)
	check("90 degrees", temperatureLevel(90), LevelBad)
}

func TestProbeLocal(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if !probeLocal(port) {
		t.Error("an open port should answer")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if probeLocal(port) {
		t.Error("a closed port should not answer")
	}
}

// Each probe waits for the other two, so this only ends if all three run at once.
func TestServicesAreProbedInParallel(t *testing.T) {
	var started sync.WaitGroup
	started.Add(3)
	system := System{probe: func(int) bool { started.Done(); started.Wait(); return true }}
	done := make(chan Services, 1)
	go func() { done <- system.services() }()
	select {
	case got := <-done:
		if !got.Jellyfin || !got.Samba || !got.T3Code {
			t.Errorf("services = %+v", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the probes run one after another")
	}
}

// The PS4 asks another chip for its temperature, and that chip may never answer.
func TestStatusDoesNotWaitForASilentSensor(t *testing.T) {
	root := t.TempDir()
	sensors := filepath.Join(root, "sys/class/hwmon/hwmon0")
	if err := os.MkdirAll(sensors, 0o755); err != nil {
		t.Fatal(err)
	}
	silent := filepath.Join(sensors, "temp1_input")
	if err := syscall.Mkfifo(silent, 0o600); err != nil {
		t.Fatal(err)
	}
	system := System{root: root, probe: closedPorts, thermometer: &thermometer{}, fan: &fanReader{}}

	start := time.Now()
	first, second := system.status(), system.status()

	if elapsed := time.Since(start); elapsed > 4*sensorTimeout {
		t.Errorf("two answers took %v", elapsed)
	}
	if first.Temperature != nil || second.Temperature != nil || first.Disk == nil {
		t.Errorf("got %+v and %+v, want everything but the temperature", first, second)
	}

	// When it finally answers, the temperature comes back.
	writer, err := os.OpenFile(silent, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.WriteString("61000\n"); err != nil {
		t.Fatal(err)
	}
	// An ordinary file takes its place, so a new reading gets the same answer as the late one.
	if err := os.Remove(silent); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(silent, []byte("61000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	if got := system.status().Temperature; got == nil || got.Celsius != 61 {
		t.Errorf("temperature = %+v, want 61", got)
	}
}

func TestFanAndLight(t *testing.T) {
	const crit = "sys/class/hwmon/hwmon3/temp1_crit"
	driver := map[string]string{"sys/class/hwmon/hwmon3/name": "ps4_fan\n", crit: "75000\n"}
	for name, test := range map[string]struct {
		files map[string]string
		want  string // the fan and the light as the page gets them
	}{
		"nothing chosen":      {nil, `{"mode":null,"target":75} null`},
		"chosen":              {map[string]string{"var/lib/ps4-server/fan": "max\n", "var/lib/ps4-server/light": "purple\n", crit: "60000\n"}, `{"mode":"max","target":60} "purple"`},
		"chosen, not applied": {map[string]string{"var/lib/ps4-server/fan": "max\n"}, `{"mode":"max","target":75} null`},
		"unknown words":       {map[string]string{"var/lib/ps4-server/fan": "blue\n", "var/lib/ps4-server/light": "cool\n"}, `{"mode":null,"target":75} null`},
		"too long":            {map[string]string{"var/lib/ps4-server/light": strings.Repeat("blue", 100)}, `{"mode":null,"target":75} null`},
		"broken reading":      {map[string]string{crit: "broken\n", "var/lib/ps4-server/light": "blue\n"}, `null "blue"`},
		"impossible reading":  {map[string]string{crit: "0\n"}, `null null`},
		"only another sensor": {map[string]string{"sys/class/hwmon/hwmon3/name": "k10temp\n"}, `null null`},
	} {
		files := map[string]string{}
		for _, source := range []map[string]string{driver, test.files} {
			for path, content := range source {
				files[path] = content
			}
		}
		system := System{root: fakeRoot(t, files), probe: closedPorts, thermometer: &thermometer{}, fan: &fanReader{}}
		status := system.status()
		fan, fanErr := json.Marshal(status.Fan)
		light, lightErr := json.Marshal(status.Light)
		if got := string(fan) + " " + string(light); got != test.want || fanErr != nil || lightErr != nil {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}

// The fan's temperature comes from the same chip that may never answer.
func TestStatusDoesNotWaitForASilentFan(t *testing.T) {
	root := fakeRoot(t, map[string]string{"sys/class/hwmon/hwmon0/name": "ps4_fan\n"})
	if err := syscall.Mkfifo(filepath.Join(root, "sys/class/hwmon/hwmon0/temp1_crit"), 0o600); err != nil {
		t.Fatal(err)
	}
	system := System{root: root, probe: closedPorts, thermometer: &thermometer{}, fan: &fanReader{}}

	start := time.Now()
	first, second := system.status(), system.status()

	if elapsed := time.Since(start); elapsed > 4*sensorTimeout {
		t.Errorf("two answers took %v", elapsed)
	}
	if first.Fan != nil || second.Fan != nil || first.Disk == nil {
		t.Errorf("got %+v and %+v, want everything but the fan", first, second)
	}
}
