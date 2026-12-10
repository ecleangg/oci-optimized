package main

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	in := `# comment

A=1
export B = two
C="x\ny \"q\" \\"
D='raw\n'
E=
F=a=b
`
	got, err := parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "1", "B": "two", "C": "x\ny \"q\" \\", "D": `raw\n`, "E": "", "F": "a=b"}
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
	for _, in := range []string{"NOEQUALS", "1A=x", "A-B=x", `A="open`} {
		if _, err := parse(strings.NewReader(in)); err == nil {
			t.Errorf("%q: expected an error", in)
		}
	}
}
