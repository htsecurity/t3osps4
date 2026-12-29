package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	sectorBytes = 512 // the kernel counts a disk in these, whatever the disk has

	// user nice system idle iowait irq softirq steal. The two after these are already inside the first ones.
	cpuFields    = 8
	cpuIdleField = 3
	cpuWaitField = 4 // waiting for a disk: the core has nothing to do meanwhile
)

// counters are numbers that only grow. What happened in between is the difference of two of these.
type counters struct {
	at   time.Duration      // since the panel started
	cpu  map[string]cpuTime // "cpu" is the whole processor, "cpu0" its first core
	net  map[string]traffic // each real connection, by name
	disk *traffic           // of this Linux
}

type cpuTime struct{ total, idle uint64 } // in ticks

type traffic struct{ in, out uint64 } // in bytes: down and up, or read and written

func (s System) counters(at time.Duration) counters {
	return counters{
		at:   at,
		cpu:  readCPUTimes(s.path("/proc/stat")),
		net:  readNetwork(s.path("/sys/class/net")),
		disk: readDiskTraffic(s.path("/proc/self/mountinfo"), s.path("/sys/dev/block")),
	}
}

func readCPUTimes(path string) map[string]cpuTime {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	times := map[string]cpuTime{}
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if len(fields) <= cpuFields || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}
		var one cpuTime
		for i, field := range fields[1 : 1+cpuFields] {
			ticks, err := strconv.ParseUint(field, 10, 63)
			if err != nil {
				return nil
			}
			one.total += ticks
			if i == cpuIdleField || i == cpuWaitField {
				one.idle += ticks
			}
		}
		times[fields[0]] = one
	}
	return times
}

// readNetwork leaves out the connections that have no device behind: the ones of containers, and Tailscale.
func readNetwork(folder string) map[string]traffic {
	devices, err := filepath.Glob(filepath.Join(folder, "*", "device"))
	if err != nil {
		return nil
	}
	all := map[string]traffic{}
	for _, device := range devices {
		connection := filepath.Dir(device)
		in, out := readNumber(filepath.Join(connection, "statistics/rx_bytes")), readNumber(filepath.Join(connection, "statistics/tx_bytes"))
		if in != nil && out != nil {
			all[filepath.Base(connection)] = traffic{*in, *out}
		}
	}
	return all
}

// readDiskTraffic follows "/" to the disk, the partition or the map of blocks that holds it. For
// btrfs, also on one disk, and for a file system that spreads over several, the kernel gives a number
// that is of no disk. Then this is nil.
func readDiskTraffic(mounts, blocks string) *traffic {
	raw, err := os.ReadFile(mounts)
	if err != nil {
		return nil
	}
	device := ""
	for line := range strings.Lines(string(raw)) {
		// "36 35 8:2 / / rw,relatime ...". A later mount covers an earlier one.
		if fields := strings.Fields(line); len(fields) > 4 && fields[4] == "/" {
			device = fields[2]
		}
	}
	if device == "" {
		return nil
	}
	raw, err = os.ReadFile(filepath.Join(blocks, device, "stat"))
	fields := strings.Fields(string(raw))
	if err != nil || len(fields) < 7 {
		return nil
	}
	read, readErr := strconv.ParseUint(fields[2], 10, 54)
	written, writtenErr := strconv.ParseUint(fields[6], 10, 54)
	if readErr != nil || writtenErr != nil {
		return nil
	}
	return &traffic{read * sectorBytes, written * sectorBytes}
}

func readNumber(path string) *uint64 {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	number, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return nil
	}
	return &number
}

// load is the share of the time that a core was busy, or nil if no time went by.
func load(before, after cpuTime) *float64 {
	if after.total <= before.total {
		return nil
	}
	// The kernel says that the time of waiting for a disk can go back a little.
	idle := uint64(0)
	if after.idle > before.idle {
		idle = after.idle - before.idle
	}
	return rounded(100 * max(0, 1-float64(idle)/float64(after.total-before.total)))
}

func (c counters) loadSince(before counters, name string) *float64 {
	first, hadIt := before.cpu[name]
	second, hasIt := c.cpu[name]
	if !hadIt || !hasIt {
		return nil
	}
	return load(first, second)
}

// coresSince is the load of each core, in order, or nil.
func (c counters) coresSince(before counters) []float64 {
	type core struct {
		number int
		load   float64
	}
	var cores []core
	for name := range c.cpu {
		number, err := strconv.Atoi(strings.TrimPrefix(name, "cpu"))
		if busy := c.loadSince(before, name); err == nil && busy != nil {
			cores = append(cores, core{number, *busy})
		}
	}
	slices.SortFunc(cores, func(a, b core) int { return a.number - b.number })
	var loads []float64
	for _, one := range cores {
		loads = append(loads, one.load)
	}
	return loads
}

// networkSince adds up the connections that were there both times. One that has just appeared
// brings everything that it ever carried, and that did not happen now.
func (c counters) networkSince(before counters) (in, out *float64) {
	var first, second traffic
	found := false
	for name, now := range c.net {
		then, was := before.net[name]
		if !was {
			continue
		}
		if now.in < then.in || now.out < then.out {
			return nil, nil // it started again from zero, and nobody knows what it had before
		}
		found = true
		first = traffic{first.in + then.in, first.out + then.out}
		second = traffic{second.in + now.in, second.out + now.out}
	}
	if !found {
		return nil, nil
	}
	return first.until(second, c.at-before.at)
}

func (c counters) diskSince(before counters) (read, written *float64) {
	if before.disk == nil || c.disk == nil {
		return nil, nil
	}
	return before.disk.until(*c.disk, c.at-before.at)
}

// until is what went by each second. Without time in between, or when a counter goes back, there is no answer.
func (t traffic) until(later traffic, elapsed time.Duration) (in, out *float64) {
	if elapsed <= 0 || later.in < t.in || later.out < t.out {
		return nil, nil
	}
	seconds := elapsed.Seconds()
	return rounded(float64(later.in-t.in) / seconds), rounded(float64(later.out-t.out) / seconds)
}
