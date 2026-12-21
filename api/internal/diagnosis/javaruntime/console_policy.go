package javaruntime

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var (
	ErrConsoleDenied = errors.New("Arthas console command denied by scope policy")
	ErrConsolePolicy = errors.New("invalid Arthas command policy")
	consoleName      = regexp.MustCompile("^[a-z][a-z0-9_-]*$")
)

type ConsolePolicy struct {
	Blacklist []string `json:"blacklist"`
	Whitelist []string `json:"whitelist"`
	Revision  int64    `json:"revision"`
}

// Normalize names, never arguments. ALL is reserved for the blacklist.
func (p ConsolePolicy) Normalize() (ConsolePolicy, error) {
	if p.Revision < 0 || p.Blacklist == nil || p.Whitelist == nil {
		return ConsolePolicy{}, ErrConsolePolicy
	}
	result := ConsolePolicy{Blacklist: []string{}, Whitelist: []string{}, Revision: p.Revision}
	for i, names := range [][]string{p.Blacklist, p.Whitelist} {
		dest := &result.Blacklist
		if i == 1 {
			dest = &result.Whitelist
		}
		for _, raw := range names {
			key := strings.ToLower(strings.TrimSpace(raw))
			if !consoleName.MatchString(key) || (i == 1 && key == "all") {
				return ConsolePolicy{}, ErrConsolePolicy
			}
			if key == "all" {
				key = "ALL"
			}
			if !slices.Contains(*dest, key) {
				*dest = append(*dest, key)
			}
		}
	}
	return result, nil
}

func (p ConsolePolicy) Decision(normalized string) string {
	name, _, _ := strings.Cut(normalized, " ")
	switch {
	case slices.Contains(p.Whitelist, name):
		return "whitelist"
	case slices.Contains(p.Blacklist, "ALL"), slices.Contains(p.Blacklist, name):
		return "denied"
	default:
		return "default"
	}
}

// The secure runner receives a single batch-file line. Reject command chains,
// background jobs and redirection while preserving quoted expressions verbatim.
func ConsoleCommand(input string) (string, error) {
	if len(input) > 2048 || strings.IndexFunc(input, func(r rune) bool { return (unicode.IsControl(r) && r != '\t') || r == '\u2028' || r == '\u2029' }) >= 0 {
		return "", ErrInvalidCommand
	}
	command := strings.Trim(input, " \t")
	idx := strings.IndexAny(command, " \t")
	if idx < 0 {
		idx = len(command)
	}
	name := strings.ToLower(command[:idx])
	if name == "all" || !consoleName.MatchString(name) {
		return "", ErrInvalidCommand
	}
	args := strings.TrimLeft(command[idx:], " \t")
	if args == "" {
		return name, nil
	}
	var quote rune
	escaped := false
	for _, r := range args {
		if quote != 0 {
			switch {
			case escaped:
				escaped = false
			case r == '\\':
				escaped = true
			case r == quote:
				quote = 0
			}
		} else {
			switch r {
			case '"', '\'':
				quote = r
			case ';', '|', '&', '>', '<':
				return "", ErrInvalidCommand
			}
		}
	}
	if quote != 0 {
		return "", ErrInvalidCommand
	}
	return name + " " + args, nil
}
