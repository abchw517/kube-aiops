package javaruntime

import (
	"strings"
	"testing"
)

func TestConsoleSingleCommandAndNames(t *testing.T) {
	for _, cmd := range []string{"thread -n 300", "heapdump /tmp/f.hprof", "sysprop", "watch com.Shop submit '{params,  returnObj}' '#cost > 50' -n 1", "help", "trace demo.Order submit", "dashboard"} {
		got, err := ConsoleCommand(cmd)
		if err != nil || got != cmd {
			t.Errorf("%q => %q, %v", cmd, got, err)
		}
	}
	for _, cmd := range []string{"", "ALL", "\t\nthread", "thread\rstop", "thread\x00", "thread | stop", "thread 1 ; stop", "thread 1 > tmp", "thread 1 &", "jvm 'unfinished", "thread\u2028stop", strings.Repeat("x", 2049)} {
		if _, err := ConsoleCommand(cmd); err == nil {
			t.Errorf("accepted %q", cmd)
		}
	}
	p, err := (ConsolePolicy{Blacklist: []string{"Thread", "thread", "trace"}, Whitelist: []string{" TRACE "}}).Normalize()
	if err != nil || len(p.Blacklist) != 2 {
		t.Fatalf("normalization: %+v %v", p, err)
	}
	for cmd, want := range map[string]string{"THREAD -n 8": "denied", "threadpool": "default", "trace com.Shop save": "whitelist", "help thread": "default"} {
		normalized, err := ConsoleCommand(cmd)
		if err != nil || p.Decision(normalized) != want {
			t.Fatalf("%s: %v %v", cmd, p.Decision(normalized), err)
		}
	}
	for _, names := range [][]string{nil, {"ALL"}, {"thread -n 3"}, {"*"}, {"trace;help"}, {""}} {
		if _, err := (ConsolePolicy{Blacklist: []string{}, Whitelist: names}).Normalize(); err == nil {
			t.Errorf("accepted %v", names)
		}
	}
}
