package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func number(value float64) *float64 { return &value }

func same(a, b *float64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func shown(value *float64) string {
	if value == nil {
		return "nothing"
	}
	return fmt.Sprint(*value)
}

func wantNumber(t *testing.T, name string, got, want *float64) {
	t.Helper()
	if !same(got, want) {
		t.Errorf("%s = %s, want %s", name, shown(got), shown(want))
	}
}

func TestLoadOfACore(t *testing.T) {
	for name, test := range map[string]struct {
		before, after cpuTime
		want          *float64
	}{
		"half":                     {cpuTime{1000, 500}, cpuTime{1200, 600}, number(50)},
		"idle":                     {cpuTime{1000, 500}, cpuTime{1200, 700}, number(0)},
		"busy":                     {cpuTime{1000, 500}, cpuTime{1200, 500}, number(100)},
		"no time went by":          {cpuTime{1000, 500}, cpuTime{1000, 500}, nil},
		"it started again":         {cpuTime{1000, 500}, cpuTime{10, 5}, nil},
		"the wait went back":       {cpuTime{1000, 500}, cpuTime{1200, 490}, number(100)},
		"idle for longer than all": {cpuTime{1000, 500}, cpuTime{1200, 900}, number(0)},
		"after years":              {cpuTime{1 << 60, 1 << 59}, cpuTime{1<<60 + 1000, 1<<59 + 750}, number(25)},
	} {
		wantNumber(t, name, load(test.before, test.after), test.want)
	}
}

func TestProcessorTimes(t *testing.T) {
	root := fakeRoot(t, map[string]string{"proc/stat": "cpu  10 1 2 100 5 0 1 0 7 0\ncpu10 1 0 0 9 0 0 0 0 0 0\ncpu2 3 0 0 7 0 0 0 0 0 0\nintr 1 2 3 4 5 6 7 8 9\ncpufreq 1\n"})
	got := readCPUTimes(filepath.Join(root, "proc/stat"))
	want := map[string]cpuTime{"cpu": {119, 105}, "cpu10": {10, 9}, "cpu2": {10, 7}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("times = %v, want %v", got, want)
	}
	for _, content := range []string{"", "cpu 1 2 3\n", "cpu a 1 1 1 1 1 1 1 1\n", "cpu -1 1 1 1 1 1 1 1 1\n"} {
		broken := fakeRoot(t, map[string]string{"stat": content})
		if got := readCPUTimes(filepath.Join(broken, "stat")); len(got) != 0 {
			t.Errorf("%q = %v, want nothing", content, got)
		}
	}
}

func TestCoresAreInOrderAndOnlyTheOnesThatWereThere(t *testing.T) {
	before := counters{cpu: map[string]cpuTime{"cpu": {100, 0}, "cpu2": {100, 0}, "cpu10": {100, 0}, "cpu1": {100, 0}}}
	after := counters{cpu: map[string]cpuTime{"cpu": {300, 0}, "cpu2": {200, 80}, "cpu10": {200, 90}, "cpu0": {200, 0}}}
	if got, want := after.coresSince(before), []float64{20, 10}; !slices.Equal(got, want) {
		t.Errorf("cores = %v, want %v", got, want)
	}
	if got := after.coresSince(counters{}); got != nil {
		t.Errorf("cores without a first look = %v", got)
	}
}

func TestTrafficOfTheNetworkAndTheDisk(t *testing.T) {
	at := func(seconds int, net map[string]traffic, disk *traffic) counters {
		return counters{at: time.Duration(seconds) * time.Second, net: net, disk: disk}
	}
	cable := map[string]traffic{"eth0": {1000, 2000}}
	for name, test := range map[string]struct {
		before, after counters
		in, out       *float64
	}{
		"two seconds":            {at(0, cable, nil), at(2, map[string]traffic{"eth0": {3000, 2100}}, nil), number(1000), number(50)},
		"two connections":        {at(0, map[string]traffic{"eth0": {0, 0}, "wlan0": {0, 0}}, nil), at(1, map[string]traffic{"eth0": {10, 1}, "wlan0": {20, 2}}, nil), number(30), number(3)},
		"one has just appeared":  {at(0, cable, nil), at(2, map[string]traffic{"eth0": {1200, 2000}, "wlan0": {1 << 40, 1 << 40}}, nil), number(100), number(0)},
		"one has gone":           {at(0, map[string]traffic{"eth0": {0, 0}, "wlan0": {9, 9}}, nil), at(1, map[string]traffic{"eth0": {7, 7}}, nil), number(7), number(7)},
		"only new ones":          {at(0, nil, nil), at(2, cable, nil), nil, nil},
		"none":                   {at(0, nil, nil), at(2, nil, nil), nil, nil},
		"it goes back":           {at(0, cable, nil), at(2, map[string]traffic{"eth0": {10, 2100}}, nil), nil, nil},
		"no time in between":     {at(2, cable, nil), at(2, map[string]traffic{"eth0": {3000, 2100}}, nil), nil, nil},
		"more than four billion": {at(0, map[string]traffic{"eth0": {1<<33 - 100, 0}}, nil), at(1, map[string]traffic{"eth0": {1<<33 + 100, 0}}, nil), number(200), number(0)},
	} {
		in, out := test.after.networkSince(test.before)
		wantNumber(t, name+": down", in, test.in)
		wantNumber(t, name+": up", out, test.out)
	}

	disk := at(0, nil, &traffic{4096, 0})
	read, written := at(4, nil, &traffic{8192, 2048}).diskSince(disk)
	wantNumber(t, "read", read, number(1024))
	wantNumber(t, "written", written, number(512))
	for name, after := range map[string]counters{"without a disk": at(4, nil, nil), "a disk that goes back": at(4, nil, &traffic{0, 2048})} {
		read, written := after.diskSince(disk)
		wantNumber(t, name, read, nil)
		wantNumber(t, name, written, nil)
	}
}

func TestOnlyRealConnectionsCount(t *testing.T) {
	root := fakeRoot(t, map[string]string{
		"net/eth0/device/vendor": "x", "net/eth0/statistics/rx_bytes": "10\n", "net/eth0/statistics/tx_bytes": "20\n",
		"net/docker0/statistics/rx_bytes": "1000\n", "net/docker0/statistics/tx_bytes": "1000\n",
		"net/wlan0/device/vendor": "x", "net/wlan0/statistics/rx_bytes": "broken\n", "net/wlan0/statistics/tx_bytes": "1\n",
	})
	if got, want := readNetwork(filepath.Join(root, "net")), (map[string]traffic{"eth0": {10, 20}}); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("network = %v, want %v", got, want)
	}
}

func TestTheDiskIsTheOneOfThisLinux(t *testing.T) {
	const stat = "10 0 8 0 5 0 16 0 0 0 0 0 0 0 0 0 0\n"
	mount := func(device, point string) string {
		return "28 1 " + device + " / " + point + " rw,relatime shared:1 - ext4 /dev/x rw\n"
	}
	for name, test := range map[string]struct {
		mounts, device, stat string
		want                 *traffic
	}{
		"a partition":        {mount("8:1", "/boot") + mount("8:2", "/"), "8:2", stat, &traffic{8 * 512, 16 * 512}},
		"a map of blocks":    {mount("254:0", "/"), "254:0", stat, &traffic{8 * 512, 16 * 512}},
		"a later mount":      {mount("0:2", "/") + mount("8:2", "/"), "8:2", stat, &traffic{8 * 512, 16 * 512}},
		"btrfs or several":   {mount("0:28", "/"), "8:2", stat, nil},
		"nothing mounted":    {"", "8:2", stat, nil},
		"a short line":       {"28 1 8:2\n", "8:2", stat, nil},
		"numbers are broken": {mount("8:2", "/"), "8:2", "10 0 x 0 5 0 16 0\n", nil},
		"too few numbers":    {mount("8:2", "/"), "8:2", "10 0 8\n", nil},
	} {
		root := fakeRoot(t, map[string]string{"mountinfo": test.mounts, "block/" + test.device + "/stat": test.stat})
		got := readDiskTraffic(filepath.Join(root, "mountinfo"), filepath.Join(root, "block"))
		if (got == nil) != (test.want == nil) || got != nil && *got != *test.want {
			t.Errorf("%s: %v, want %v", name, got, test.want)
		}
	}
	if got := readDiskTraffic(filepath.Join(t.TempDir(), "missing"), os.TempDir()); got != nil {
		t.Errorf("without the list of mounts: %v", got)
	}
}
