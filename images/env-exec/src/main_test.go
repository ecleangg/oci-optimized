package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParse(t *testing.T) {
	in := "# comment\n\nA=1\r\nexport B = two\nC=\"x\\ny \\\"q\\\" \\\\\"\nD='raw\\n'\nE=\nF=a=b\nG=\"no escapes\""
	got := map[string]string{}
	if msg := parse(in, func(k, v string) error { got[k] = v; return nil }); msg != "" {
		t.Fatal(msg)
	}
	want := map[string]string{"A": "1", "B": "two", "C": "x\ny \"q\" \\", "D": `raw\n`, "E": "", "F": "a=b", "G": "no escapes"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{"NOEQUALS", "1A=x", "A-B=x", `A="open`, `A="`} {
		if parse(in, func(string, string) error { return nil }) == "" {
			t.Errorf("%q: expected an error", in)
		}
	}
}

func TestLookPath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plain"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/nonexistent:"+dir)
	if got := lookPath("tool"); got != exe {
		t.Errorf("lookPath(tool) = %q, want %q", got, exe)
	}
	if got := lookPath("plain"); got != "" {
		t.Errorf("lookPath(plain) = %q, want not found", got)
	}
	if got := lookPath("./x"); got != "./x" {
		t.Errorf("lookPath(./x) = %q", got)
	}
}
