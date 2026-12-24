// ipmi-start writes ipmi_exporter's module file with the BMC password in it, then execs the exporter.
// ipmi_exporter takes the password only inline in its config, and the image has no shell to put it there.
//
//	ipmi-start <command> [args...]
//
// IPMI_CONFIG_TEMPLATE (default /etc/ipmi_exporter/ipmi.yml.tmpl) is copied to IPMI_CONFIG_OUT (default
// /tmp/ipmi.yml, mode 0600) with the quoted token "@IPMI_PASSWORD@" replaced by the contents of
// IPMI_PASSWORD_FILE (default /run/secrets/ipmi-password), without its trailing newline, as a quoted YAML
// string. A missing password file is an empty password, unless IPMI_PASSWORD_REQUIRED=1. The command (looked
// up in PATH unless it contains a /) replaces this process, so signals and the exit code are its own.
package main

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

var version = "dev"

const token = `"@IPMI_PASSWORD@"`

func main() {
	if len(os.Args) < 2 {
		die("usage: ipmi-start <command> [args...]", 2)
	}
	if os.Args[1] == "--version" {
		os.Stdout.WriteString("ipmi-start " + version + "\n")
		return
	}
	if err := render(env("IPMI_CONFIG_TEMPLATE", "/etc/ipmi_exporter/ipmi.yml.tmpl"),
		env("IPMI_PASSWORD_FILE", "/run/secrets/ipmi-password"), env("IPMI_CONFIG_OUT", "/tmp/ipmi.yml"),
		os.Getenv("IPMI_PASSWORD_REQUIRED") == "1"); err != nil {
		die(err.Error(), 127)
	}
	bin, err := exec.LookPath(os.Args[1])
	if err != nil {
		die(err.Error(), 127)
	}
	e := syscall.Exec(bin, os.Args[1:], os.Environ())
	die(bin+": "+e.Error(), 126)
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func die(msg string, code int) {
	os.Stderr.WriteString("ipmi-start: " + msg + "\n")
	os.Exit(code)
}

func render(tmpl, pwFile, out string, required bool) error {
	t, err := os.ReadFile(tmpl)
	if err != nil {
		return err
	}
	if !bytes.Contains(t, []byte(token)) {
		return &os.PathError{Op: "render", Path: tmpl, Err: syscall.EINVAL}
	}
	pw, err := os.ReadFile(pwFile)
	if err != nil && (required || !os.IsNotExist(err)) {
		return err
	}
	p := strings.TrimRight(string(pw), "\r\n")
	if required && p == "" {
		return &os.PathError{Op: "read", Path: pwFile, Err: syscall.ENODATA}
	}
	body := bytes.ReplaceAll(t, []byte(token), []byte(strconv.Quote(p)))
	return os.WriteFile(out, body, 0o600)
}
