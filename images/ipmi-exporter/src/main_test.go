package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T, pw *string) (tmpl, pwf, out string) {
	d := t.TempDir()
	tmpl, pwf, out = filepath.Join(d, "t"), filepath.Join(d, "pw"), filepath.Join(d, "out")
	if err := os.WriteFile(tmpl, []byte("a: 1\n  pass: \"@IPMI_PASSWORD@\"\nb: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if pw != nil {
		if err := os.WriteFile(pwf, []byte(*pw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return
}

func TestRenderQuotesAndTrims(t *testing.T) {
	pw := "p\"w\\x\n"
	tmpl, pwf, out := setup(t, &pw)
	if err := render(tmpl, pwf, out, true); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if want := "a: 1\n  pass: \"p\\\"w\\\\x\"\nb: 2\n"; string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if st, _ := os.Stat(out); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestMissingPassword(t *testing.T) {
	tmpl, pwf, out := setup(t, nil)
	if err := render(tmpl, pwf, out, true); err == nil {
		t.Fatal("required but missing must fail")
	}
	if err := render(tmpl, pwf, out, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out); !strings.Contains(string(got), `pass: ""`) {
		t.Fatalf("got %q", got)
	}
}

func TestEmptyRequired(t *testing.T) {
	pw := "\n"
	tmpl, pwf, out := setup(t, &pw)
	if err := render(tmpl, pwf, out, true); err == nil {
		t.Fatal("empty required must fail")
	}
}

func TestTemplateWithoutToken(t *testing.T) {
	tmpl, pwf, out := setup(t, nil)
	if err := os.WriteFile(tmpl, []byte("a: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := render(tmpl, pwf, out, false); err == nil {
		t.Fatal("a template without the token must fail")
	}
}
