package main

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	gpuReadEvery  = 20 * time.Millisecond
	gpuRetryAfter = 5 * time.Second
	gpuLeastReads = 10 // fewer than these in one measure say nothing

	gpuBusyBit = 31 // of GRBM_STATUS: some part of the chip that draws is working
)

// The kernel of the PS4 has no gpu_busy_percent. As radeontop does, this reads a register of the chip
// many times and counts how many of them it was busy. It says nothing about the part that encodes video.
type gpuMeter struct {
	root string
	open func(node string) (gpuRegister, error)

	mutex       sync.Mutex
	busy, total int
}

type gpuRegister interface {
	read() (uint32, error)
	close()
}

// findGPU returns the device of the chip in /sys and its file in /dev, or nothing. The request that
// reads the register means something else for the driver of another chip, so the driver goes first.
func findGPU(root string) (device, node string) {
	nodes, err := filepath.Glob(filepath.Join(root, "/sys/class/drm/renderD*"))
	if err != nil {
		return "", ""
	}
	for _, one := range nodes {
		device := filepath.Join(one, "device")
		if driver, err := os.Readlink(filepath.Join(device, "driver")); err == nil && filepath.Base(driver) == "amdgpu" {
			return device, filepath.Join(root, "/dev/dri", filepath.Base(one))
		}
	}
	return "", ""
}

func (g *gpuMeter) run() {
	for {
		if _, node := findGPU(g.root); node != "" {
			if register, err := g.open(node); err == nil {
				g.count(register)
				register.close()
			}
		}
		time.Sleep(gpuRetryAfter)
	}
}

// count reads until the chip stops answering.
func (g *gpuMeter) count(register gpuRegister) {
	ticker := time.NewTicker(gpuReadEvery)
	defer ticker.Stop()
	for range ticker.C {
		value, err := register.read()
		if err != nil {
			return
		}
		g.mutex.Lock()
		g.busy += int(value >> gpuBusyBit & 1)
		g.total++
		g.mutex.Unlock()
	}
}

// percent is the share of the time that the chip was busy since the last call.
func (g *gpuMeter) percent() *float64 {
	g.mutex.Lock()
	busy, total := g.busy, g.total
	g.busy, g.total = 0, 0
	g.mutex.Unlock()
	if total < gpuLeastReads {
		return nil
	}
	return rounded(100 * float64(busy) / float64(total))
}

// readGPUMemory is only the memory that the console keeps for the chip. It can use more of the rest.
func readGPUMemory(root string) *Amount {
	device, _ := findGPU(root)
	if device == "" {
		return nil
	}
	used, total := readNumber(filepath.Join(device, "mem_info_vram_used")), readNumber(filepath.Join(device, "mem_info_vram_total"))
	if used == nil || total == nil || *total == 0 || *used > *total {
		return nil
	}
	return &Amount{Used: *used, Total: *total}
}
