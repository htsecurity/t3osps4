package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// fakeChip is busy as many times as it says, and then stops answering.
type fakeChip struct {
	busy, idle int
	closed     bool
}

func (c *fakeChip) read() (uint32, error) {
	switch {
	case c.busy > 0:
		c.busy--
		return 1<<gpuBusyBit | 0x3028, nil
	case c.idle > 0:
		c.idle--
		return 0x3028, nil // other bits, which say other things
	}
	return 0, errors.New("the chip has gone")
}

func (c *fakeChip) close() { c.closed = true }

func TestTheTimeThatTheChipIsBusy(t *testing.T) {
	meter := &gpuMeter{}
	wantNumber(t, "before any reading", meter.percent(), nil)
	meter.count(&fakeChip{busy: 9, idle: 3})
	wantNumber(t, "nine of twelve", meter.percent(), number(75))
	wantNumber(t, "right after", meter.percent(), nil)
	meter.count(&fakeChip{busy: gpuLeastReads - 1})
	wantNumber(t, "too few", meter.percent(), nil)
}

// addGPU leaves in root what the driver of a chip shows.
func addGPU(t *testing.T, root, name, driver string) string {
	t.Helper()
	device := filepath.Join(root, "sys/class/drm", name, "device")
	if err := os.MkdirAll(device, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../../bus/pci/drivers/"+driver, filepath.Join(device, "driver")); err != nil {
		t.Fatal(err)
	}
	return device
}

func TestOnlyTheChipThatThisKnowsIsAsked(t *testing.T) {
	root := t.TempDir()
	if device, node := findGPU(root); device != "" || node != "" {
		t.Errorf("without a chip: %q, %q", device, node)
	}
	addGPU(t, root, "renderD128", "i915")
	if _, node := findGPU(root); node != "" {
		t.Errorf("the chip of another maker: %q", node)
	}
	if got := readGPUMemory(root); got != nil {
		t.Errorf("the memory of another maker: %v", got)
	}
	device := addGPU(t, root, "renderD129", "amdgpu")
	if gotDevice, node := findGPU(root); gotDevice != device || node != filepath.Join(root, "dev/dri/renderD129") {
		t.Errorf("found %q, %q", gotDevice, node)
	}
}

func TestTheJournalSaysOnceWhyThereIsNoMeasure(t *testing.T) {
	var journal strings.Builder
	log.SetOutput(&journal)
	defer log.SetOutput(os.Stderr)
	root := t.TempDir()
	chip, refused := &fakeChip{}, error(syscall.EACCES)
	meter := &gpuMeter{root: root, open: func(string) (gpuRegister, error) { return chip, refused }}
	wantLines := func(when string, count int, last string) {
		t.Helper()
		lines := strings.Split(strings.TrimSpace(journal.String()), "\n")
		if len(lines) != count || !strings.HasSuffix(lines[len(lines)-1], last) {
			t.Errorf("%s, the journal says %q, want %d lines and the last one %q", when, lines, count, last)
		}
	}
	twice := func() {
		meter.explain(meter.measure())
		meter.explain(meter.measure())
	}

	twice()
	wantLines("without a chip", 1, "graphics: there is no chip with the driver amdgpu")
	addGPU(t, root, "renderD128", "amdgpu")
	twice()
	wantLines("without permission", 2, "graphics: open "+root+"/dev/dri/renderD128: permission denied")
	refused = nil
	twice()
	wantLines("when it does not answer", 3, "graphics: read the register: the chip has gone")
	if !chip.closed {
		t.Error("the file of the chip stays open")
	}
}

func TestMemoryOfTheChip(t *testing.T) {
	for name, test := range map[string]struct {
		used, total string
		want        *Amount
	}{
		"half":         {"512\n", "1024\n", &Amount{512, 1024}},
		"broken":       {"x\n", "1024\n", nil},
		"none":         {"0\n", "0\n", nil},
		"more than it": {"2048\n", "1024\n", nil},
	} {
		root := t.TempDir()
		device := addGPU(t, root, "renderD128", "amdgpu")
		for file, content := range map[string]string{"mem_info_vram_used": test.used, "mem_info_vram_total": test.total} {
			if err := os.WriteFile(filepath.Join(device, file), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := readGPUMemory(root); (got == nil) != (test.want == nil) || got != nil && *got != *test.want {
			t.Errorf("%s: %v, want %v", name, got, test.want)
		}
	}
}
