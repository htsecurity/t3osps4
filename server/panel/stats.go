package main

import (
	"math"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
)

const (
	sampleEvery  = 2 * time.Second
	historySpan  = 5 * time.Minute
	historyMax   = int(historySpan/sampleEvery) + 1
	freshFor     = 3 * sampleEvery  // an older measure is not "now"
	lookingAfter = 10 * time.Second // the page asks every two seconds while somebody looks at it
)

// Point is one measure. Whatever could not be read is null, and the line of its chart breaks there.
type Point struct {
	T           float64  `json:"t"` // seconds since the panel started: the clock of this console jumps when it gets network
	CPU         *float64 `json:"cpu"`
	GPU         *float64 `json:"gpu"`
	Memory      *float64 `json:"memory"`
	Temperature *float64 `json:"temperature"`
	Down        *float64 `json:"down"`
	Up          *float64 `json:"up"`
	Read        *float64 `json:"read"`
	Write       *float64 `json:"write"`
}

// Amount is what is used of a total, in bytes. A total of zero means that there is none, as in a
// machine without swap.
type Amount struct {
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

// Stats is the answer of /api/stats. Percentages go from 0 to 100, and rates are bytes each second.
type Stats struct {
	Interval float64 `json:"interval"` // seconds between two points
	Span     float64 `json:"span"`     // seconds that the charts show
	At       float64 `json:"at"`       // this moment, in the same clock as the points
	History  []Point `json:"history"`  // empty until the first measure
	Now      *Point  `json:"now"`      // the last one, unless it is old

	Cores         []float64    `json:"cores"`
	ClockMHz      *int         `json:"clock_mhz"`
	Memory        *Usage       `json:"memory"`
	Swap          *Amount      `json:"swap"`
	GPUMemory     *Amount      `json:"gpu_memory"`
	Temperature   *Temperature `json:"temperature"`
	Disk          *Amount      `json:"disk"`
	UptimeSeconds *int64       `json:"uptime_seconds"`
	Programs      []Program    `json:"programs"` // null if they cannot be seen, empty while they are being measured
}

// monitor measures every two seconds, also when nobody looks, so that the page opens with its five minutes.
type monitor struct {
	system System
	gpu    *gpuMeter
	clock  func() time.Duration // since the panel started

	// Only sample uses these.
	before    *counters
	processes map[string]process // of the last look, if somebody was looking
	ticks     uint64             // what the processor had counted then

	mutex    sync.Mutex
	latest   measure
	history  []Point
	programs []Program
	lookedAt time.Duration
	looked   bool
}

// measure is what the last sample knows and a point does not say.
type measure struct {
	cores       []float64
	memory      *Usage
	temperature *Temperature
}

func newMonitor(system System) *monitor {
	started := time.Now()
	return &monitor{
		system:   system,
		gpu:      &gpuMeter{root: system.root, open: openGPU},
		clock:    func() time.Duration { return time.Since(started) },
		history:  []Point{},
		programs: []Program{},
	}
}

func (m *monitor) run() {
	go m.gpu.run()
	m.sample()
	for range time.Tick(sampleEvery) {
		m.sample()
	}
}

func (m *monitor) sample() {
	hwmon := m.system.path("/sys/class/hwmon")
	now := m.system.counters(m.clock())
	before := m.before
	m.before = &now
	if before == nil {
		m.gpu.percent() // the count begins here too
		return
	}

	last := measure{
		cores:       now.coresSince(*before),
		memory:      readMemory(m.system.path("/proc/meminfo")),
		temperature: m.system.thermometer.read(func() *Temperature { return readTemperature(hwmon) }),
	}
	point := Point{T: seconds(now.at), CPU: now.loadSince(*before, "cpu"), GPU: m.gpu.percent()}
	if last.memory != nil {
		point.Memory = rounded(100 * float64(last.memory.Total-last.memory.Free) / float64(last.memory.Total))
	}
	if last.temperature != nil {
		point.Temperature = rounded(last.temperature.Celsius)
	}
	point.Down, point.Up = now.networkSince(*before)
	point.Read, point.Write = now.diskSince(*before)
	programs := m.lookAtPrograms(now)

	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.latest, m.programs = last, programs
	// A new list each time: an answer that is being written may still have the old one.
	m.history = append(slices.Clone(m.history[max(0, len(m.history)+1-historyMax):]), point)
}

// lookAtPrograms goes through every process, which costs more than all the rest: only while somebody looks.
func (m *monitor) lookAtPrograms(now counters) []Program {
	before, ticks := m.processes, m.ticks
	m.processes, m.ticks = nil, 0
	if !m.somebodyLooks(now.at) {
		return []Program{}
	}
	after := readProcesses(m.system.path("/proc"))
	whole, known := now.cpu["cpu"]
	if after == nil || !known {
		return nil
	}
	m.processes, m.ticks = after, whole.total
	if before == nil || whole.total <= ticks {
		return []Program{}
	}
	return topPrograms(before, after, whole.total-ticks)
}

func (m *monitor) somebodyLooks(at time.Duration) bool {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.looked && at-m.lookedAt < lookingAfter
}

// view is for whoever asks. What needs no comparison is read now.
func (m *monitor) view() Stats {
	at := m.clock()
	m.mutex.Lock()
	m.lookedAt, m.looked = at, true
	last, history, programs := m.latest, m.history, m.programs
	m.mutex.Unlock()

	answer := Stats{
		Interval:      sampleEvery.Seconds(),
		Span:          historySpan.Seconds(),
		At:            seconds(at),
		History:       history,
		ClockMHz:      readClock(m.system.path("/sys/devices/system/cpu")),
		Swap:          readSwap(m.system.path("/proc/meminfo")),
		GPUMemory:     readGPUMemory(m.system.root),
		Disk:          readDiskInUse(m.system.path("/")),
		UptimeSeconds: readUptime(m.system.path("/proc/uptime")),
		Programs:      programs,
	}
	if len(history) == 0 {
		return answer
	}
	if newest := history[len(history)-1]; seconds(at)-newest.T <= freshFor.Seconds() {
		answer.Now, answer.Cores, answer.Memory, answer.Temperature = &newest, last.cores, last.memory, last.temperature
	}
	return answer
}

// readClock is the average speed of the cores.
func readClock(folder string) *int {
	files, err := filepath.Glob(filepath.Join(folder, "cpu[0-9]*", "cpufreq/scaling_cur_freq"))
	if err != nil {
		return nil
	}
	sum, count := uint64(0), uint64(0)
	for _, file := range files {
		if khz := readNumber(file); khz != nil && *khz > 0 && *khz < 1e8 {
			sum, count = sum+*khz, count+1
		}
	}
	if count == 0 {
		return nil
	}
	mhz := int(sum / count / 1000)
	return &mhz
}

func readSwap(path string) *Amount {
	values := readMeminfo(path, "SwapTotal", "SwapFree")
	if values == nil || values["SwapFree"] > values["SwapTotal"] {
		return nil
	}
	return &Amount{Used: values["SwapTotal"] - values["SwapFree"], Total: values["SwapTotal"]}
}

func readDiskInUse(path string) *Amount {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return nil
	}
	return diskInUse(stat)
}

// diskInUse counts as df does. The file system keeps some blocks for root: they are not free for the
// owner, and the first page does not count them as free, but nothing uses them either.
func diskInUse(stat syscall.Statfs_t) *Amount {
	if stat.Blocks == 0 || stat.Bsize <= 0 || stat.Bfree > stat.Blocks {
		return nil
	}
	size := uint64(stat.Bsize)
	return &Amount{Used: (stat.Blocks - stat.Bfree) * size, Total: stat.Blocks * size}
}

func seconds(d time.Duration) float64 { return oneDecimal(d.Seconds()) }

// oneDecimal is all that the page shows.
func oneDecimal(value float64) float64 { return math.Round(value*10) / 10 }

func rounded(value float64) *float64 {
	short := oneDecimal(value)
	return &short
}
