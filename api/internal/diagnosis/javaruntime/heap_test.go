package javaruntime

import "testing"

func TestHeapPathAndConsoleBoundaries(t *testing.T) {
	for _, path := range []string{"/tmp/dump.hprof", "/var/diagnosis/order-1.hprof"} {
		if !ValidHeapPath(path) {
			t.Errorf("expected valid path %q", path)
		}
	}
	for _, path := range []string{"tmp/file.hprof", "/tmp/../a.hprof", "/tmp//a.hprof", "/tmp/a.hprof\n", "/tmp/a;stop.hprof", "/tmp/a.hprof/file"} {
		if ValidHeapPath(path) {
			t.Errorf("accepted invalid path %q", path)
		}
	}
	for _, command := range []string{"jvm ; stop", "thread -n 300", "heapdump /tmp/f.hprof", "memory\nstop"} {
		if _, err := ConsoleCommand(command); err == nil {
			t.Errorf("accepted invalid console command %q", command)
		}
	}
	if command, err := ConsoleCommand("  dashboard   -n 1  "); err != nil || command != "dashboard -n 1" {
		t.Errorf("did not normalize allowed command: %q, %v", command, err)
	}
}
