package javaruntime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestParseJVMDiscovery(t *testing.T) {
	const row = "1\tpid:[4026532891]\tmnt:[4026532890]\t12345\n"
	items, err := ParseJVMDiscovery(row + "27\tpid:[4026532891]\tmnt:[4026533012]\t23456\n")
	if err != nil || len(items) != 2 || items[0].PID != 1 || items[1].PID != 27 {
		t.Fatalf("unexpected candidates: %+v, %v", items, err)
	}
	items, err = ParseJVMDiscovery("")
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("expected empty candidate list: %+v, %v", items, err)
	}
	for _, input := range []string{
		strings.TrimSuffix(row, "\n"),
		row + row,
		"0\tpid:[1]\tmnt:[2]\t12345\n",
		"01\tpid:[1]\tmnt:[2]\t12345\n",
		"2147483648\tpid:[1]\tmnt:[2]\t12345\n",
		"1\tmnt:[1]\tmnt:[2]\t12345\n",
		"1\tpid:[1]\tmnt:[0]\n",
		"1\tpid:[1]\tmnt:[2]\tunexpected\n",
		strings.Repeat("x", MaxDiscoveryBytes+1),
	} {
		if got, err := ParseJVMDiscovery(input); !errors.Is(err, ErrInvalidDiscovery) || got != nil {
			t.Fatalf("invalid discovery response accepted: %v", err)
		}
	}
}

func TestParseJVMDiscoveryCandidateLimit(t *testing.T) {
	var output strings.Builder
	for pid := 1; pid <= MaxDiscoveryCandidates; pid++ {
		fmt.Fprintf(&output, "%d\tpid:[1]\tmnt:[2]\t12345\n", pid)
	}
	if items, err := ParseJVMDiscovery(output.String()); err != nil || len(items) != MaxDiscoveryCandidates {
		t.Fatalf("maximum candidate count rejected: %v", err)
	}
	fmt.Fprintf(&output, "%d\tpid:[1]\tmnt:[2]\t12345\n", MaxDiscoveryCandidates+1)
	if _, err := ParseJVMDiscovery(output.String()); !errors.Is(err, ErrInvalidDiscovery) {
		t.Fatalf("candidate overflow accepted: %v", err)
	}
}
