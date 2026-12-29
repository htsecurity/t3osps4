package main

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Level is how worried the owner should be. The page turns it into words.
type Level string

const (
	LevelGood Level = "good"
	LevelLow  Level = "low"
	LevelBad  Level = "bad"
)

const (
	gigabyte = 1_000_000_000

	// Free space, in bytes and not as a share of the disk: on 1 TB, 5 % still fits films.
	diskLowBytes = 5 * gigabyte
	diskBadBytes = 1 * gigabyte

	memoryLowRatio = 0.15
	memoryBadRatio = 0.05

	temperatureHighC = 80.0 // the console's own fan target is 75
	temperatureBadC  = 90.0
	// Outside this range the sensor is not connected or is lying.
	temperatureMinC = 1.0
	temperatureMaxC = 130.0

	probeTimeout  = 400 * time.Millisecond
	sensorTimeout = 500 * time.Millisecond

	maxStateFileBytes = 64
)

// Ports probed on 127.0.0.1.
const (
	portJellyfin = 8096
	portSamba    = 445
	portT3Code   = 3773
)

// Words that ps4-disk-guard leaves in rootDiskFile.
var rootDiskWords = []string{"internal", "usb"}

const rootDiskFile = "/run/ps4-server/root-disk"

// Usage is an amount left out of a total, in bytes.
type Usage struct {
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
	Level Level  `json:"level"`
}

type Temperature struct {
	Celsius float64 `json:"celsius"`
	Level   Level   `json:"level"`
}

// Fan is what the owner chose and the temperature that the console's own controller holds with the
// fan. There is no speed to read.
type Fan struct {
	Mode   *string `json:"mode"`
	Target int     `json:"target"`
}

type Services struct {
	Jellyfin bool `json:"jellyfin"`
	Samba    bool `json:"samba"`
	T3Code   bool `json:"t3code"`
}

// Status is the answer of /api/status. Whatever cannot be read is null, never zero.
type Status struct {
	Instance      string       `json:"instance"`
	RootDisk      *string      `json:"root_disk"` // where this Linux lives, if the disk guard said so
	UptimeSeconds *int64       `json:"uptime_seconds"`
	Memory        *Usage       `json:"memory"`
	Disk          *Usage       `json:"disk"`
	Temperature   *Temperature `json:"temperature"`
	Light         *string      `json:"light"`        // what the owner chose: the driver cannot say what it shows
	LightDriver   bool         `json:"light_driver"` // tells "nothing chosen" from "no light to manage"
	Fan           *Fan         `json:"fan"`
	Services      Services     `json:"services"`
}

// System reads the machine. root prefixes /proc, /sys, /etc and the disk that is measured.
type System struct {
	root        string
	instance    string
	probe       func(port int) bool
	thermometer *thermometer
	fan         *fanReader
}

func (s System) path(name string) string { return filepath.Join(s.root, name) }

func (s System) status() Status {
	_, lightErr := os.Stat(s.path("/sys/class/leds/ps4:white:status"))
	hwmon := s.path("/sys/class/hwmon")
	var temperature *Temperature
	var fan *Fan
	var wait sync.WaitGroup
	wait.Go(func() { temperature = s.thermometer.read(func() *Temperature { return readTemperature(hwmon) }) })
	wait.Go(func() { fan = s.fan.read(func() *Fan { return readFan(hwmon, s.path("/var/lib/ps4-server/fan")) }) })
	wait.Wait()
	return Status{
		Instance:      s.instance,
		RootDisk:      readWord(s.path(rootDiskFile), rootDiskWords),
		UptimeSeconds: readUptime(s.path("/proc/uptime")),
		Memory:        readMemory(s.path("/proc/meminfo")),
		Disk:          readDisk(s.path("/")),
		Temperature:   temperature,
		Light:         readWord(s.path("/var/lib/ps4-server/light"), lightWords),
		LightDriver:   lightErr == nil,
		Fan:           fan,
		Services:      s.services(),
	}
}

func (s System) services() Services {
	var result Services
	var wait sync.WaitGroup
	wait.Go(func() { result.Jellyfin = s.probe(portJellyfin) })
	wait.Go(func() { result.Samba = s.probe(portSamba) })
	wait.Go(func() { result.T3Code = s.probe(portT3Code) })
	wait.Wait()
	return result
}

func probeLocal(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), probeTimeout)
	if err != nil {
		return false
	}
	_ = conn.Close() // the connection was the whole question
	return true
}

func readUptime(path string) *int64 {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return nil
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || !(seconds >= 0 && seconds < 1e12) {
		return nil
	}
	whole := int64(seconds)
	return &whole
}

func readMemory(path string) *Usage {
	values := readMeminfo(path, "MemTotal", "MemAvailable")
	total, free := values["MemTotal"], values["MemAvailable"]
	if values == nil || total == 0 || free > total {
		return nil
	}
	return &Usage{Free: free, Total: total, Level: memoryLevel(free, total)}
}

// readMeminfo returns these lines of /proc/meminfo, in bytes, or nil if any of them cannot be read.
func readMeminfo(path string, names ...string) map[string]uint64 {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()

	values := map[string]uint64{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		name, rest, found := strings.Cut(scanner.Text(), ":")
		fields := strings.Fields(rest)
		if !found || len(fields) == 0 || !slices.Contains(names, name) {
			continue
		}
		kib, err := strconv.ParseUint(fields[0], 10, 53)
		if err != nil {
			return nil
		}
		values[name] = kib * 1024
	}
	if scanner.Err() != nil || len(values) != len(names) {
		return nil
	}
	return values
}

func memoryLevel(free, total uint64) Level {
	switch ratio := float64(free) / float64(total); {
	case ratio < memoryBadRatio:
		return LevelBad
	case ratio < memoryLowRatio:
		return LevelLow
	}
	return LevelGood
}

func readDisk(path string) *Usage {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil || stat.Blocks == 0 || stat.Bsize <= 0 {
		return nil
	}
	size := uint64(stat.Bsize)
	free := stat.Bavail * size
	return &Usage{Free: free, Total: stat.Blocks * size, Level: diskLevel(free)}
}

func diskLevel(free uint64) Level {
	switch {
	case free < diskBadBytes:
		return LevelBad
	case free < diskLowBytes:
		return LevelLow
	}
	return LevelGood
}

// sensor keeps a silent chip from holding every answer: the PS4 asks another chip for its
// temperatures, and a driver can wait for it for a long time. At most one reading is in progress.
type sensor[T any] struct {
	mutex   sync.Mutex
	current *reading[T]
}

type (
	thermometer = sensor[Temperature]
	fanReader   = sensor[Fan]
)

type reading[T any] struct {
	done  chan struct{} // closed once value is set
	value *T
}

func (s *sensor[T]) read(get func() *T) *T {
	reading := s.start(get)
	select {
	case <-reading.done:
		return reading.value
	case <-time.After(sensorTimeout):
		return nil
	}
}

// start joins the reading in progress, or begins one.
func (s *sensor[T]) start(get func() *T) *reading[T] {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.current != nil {
		select {
		case <-s.current.done:
		default:
			return s.current
		}
	}
	next := &reading[T]{done: make(chan struct{})}
	s.current = next
	go func() {
		next.value = get()
		close(next.done)
	}()
	return next
}

// readTemperature returns the hottest believable sensor, or nil when there is none.
func readTemperature(hwmon string) *Temperature {
	inputs, err := filepath.Glob(filepath.Join(hwmon, "*", "temp*_input"))
	if err != nil {
		return nil
	}
	hottest := 0.0
	for _, input := range inputs {
		raw, err := os.ReadFile(input)
		if err != nil {
			continue // a sensor that is powered down answers with an error
		}
		millis, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
		celsius := float64(millis) / 1000
		if err != nil || celsius < temperatureMinC || celsius > temperatureMaxC {
			continue
		}
		hottest = max(hottest, celsius)
	}
	if hottest == 0 {
		return nil
	}
	return &Temperature{Celsius: hottest, Level: temperatureLevel(hottest)}
}

func temperatureLevel(celsius float64) Level {
	switch {
	case celsius >= temperatureBadC:
		return LevelBad
	case celsius >= temperatureHighC:
		return LevelLow
	}
	return LevelGood
}

// readFan finds the fan by its name: hwmonN changes between starts, and the processor has its own sensor.
func readFan(hwmon, choice string) *Fan {
	names, err := filepath.Glob(filepath.Join(hwmon, "*", "name"))
	if err != nil {
		return nil
	}
	for _, name := range names {
		raw, err := os.ReadFile(name)
		if err != nil || strings.TrimSpace(string(raw)) != "ps4_fan" {
			continue
		}
		raw, err = os.ReadFile(filepath.Join(filepath.Dir(name), "temp1_crit"))
		if err != nil {
			return nil
		}
		millis, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if celsius := float64(millis) / 1000; err != nil || celsius < temperatureMinC || celsius > temperatureMaxC {
			return nil
		}
		return &Fan{Mode: readWord(choice, fanWords), Target: millis / 1000}
	}
	return nil
}

// readWord returns the word saved in path if it is one of words.
func readWord(path string, words []string) *string {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxStateFileBytes))
	if word := strings.TrimSpace(string(raw)); err == nil && slices.Contains(words, word) {
		return &word
	}
	return nil
}
