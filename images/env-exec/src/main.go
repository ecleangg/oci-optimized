// env-exec loads a secrets file into the environment and execs a command, so images without a
// shell (scratch, distroless) can take secrets from a file instead of the container config.
//
//	env-exec <command> [args...]
//
// The file is ENV_EXEC_FILE (default /run/secrets/app.env): KEY=VALUE lines, blank lines and #
// comments ignored, an optional `export ` prefix, values optionally wrapped in single or double
// quotes (double quotes understand \n, \", \\). Its values override the environment. A missing
// file is fine unless ENV_EXEC_REQUIRED=1. The command (looked up in PATH unless it contains a /)
// replaces this process, so signals and the exit code are the command's own.
//
// Kept to os and syscall only (no fmt, os/exec or maps) for a small binary and no allocation
// beyond the file read.
package main

import (
	"os"
	"strconv"
	"syscall"
)

var version = "dev"

const defaultFile = "/run/secrets/app.env"

func main() {
	if len(os.Args) < 2 {
		die("usage: env-exec <command> [args...]", 2)
	}
	if os.Args[1] == "--version" {
		os.Stdout.WriteString("env-exec " + version + "\n")
		return
	}
	if err := load(); err != "" {
		die(err, 127)
	}
	bin := lookPath(os.Args[1])
	if bin == "" {
		die(os.Args[1]+": not found in PATH", 127)
	}
	e := syscall.Exec(bin, os.Args[1:], os.Environ())
	die(bin+": "+e.Error(), 126)
}

func die(msg string, code int) {
	os.Stderr.WriteString("env-exec: " + msg + "\n")
	os.Exit(code)
}

func load() string {
	path := os.Getenv("ENV_EXEC_FILE")
	if path == "" {
		path = defaultFile
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && os.Getenv("ENV_EXEC_REQUIRED") != "1" {
			return ""
		}
		return err.Error()
	}
	os.Unsetenv("ENV_EXEC_FILE")
	os.Unsetenv("ENV_EXEC_REQUIRED")
	if msg := parse(string(data), os.Setenv); msg != "" {
		return path + ": " + msg
	}
	return ""
}

// parse calls set for every KEY=VALUE line of s and returns an error message, or "".
func parse(s string, set func(k, v string) error) string {
	for n := 1; len(s) > 0; n++ {
		var line string
		if i := indexByte(s, '\n'); i >= 0 {
			line, s = s[:i], s[i+1:]
		} else {
			line, s = s, ""
		}
		line = trim(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if len(line) > 7 && line[:7] == "export " {
			line = line[7:]
		}
		eq := indexByte(line, '=')
		if eq < 0 {
			return "line " + strconv.Itoa(n) + ": expected KEY=VALUE"
		}
		key := trim(line[:eq])
		if !validKey(key) {
			return "line " + strconv.Itoa(n) + ": invalid key"
		}
		val, ok := unquote(trim(line[eq+1:]))
		if !ok {
			return "line " + strconv.Itoa(n) + ": unterminated quote"
		}
		if err := set(key, val); err != nil {
			return err.Error()
		}
	}
	return ""
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func trim(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\r') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

func validKey(k string) bool {
	if k == "" || k[0] >= '0' && k[0] <= '9' {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if c != '_' && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func unquote(v string) (string, bool) {
	if v == "" || v[0] != '"' && v[0] != '\'' {
		return v, true
	}
	q := v[0]
	if len(v) < 2 || v[len(v)-1] != q {
		return "", false
	}
	v = v[1 : len(v)-1]
	if q == '\'' || indexByte(v, '\\') < 0 {
		return v, true
	}
	b := make([]byte, 0, len(v))
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c == '\\' && i+1 < len(v) {
			switch v[i+1] {
			case 'n':
				c = '\n'
				i++
			case '"', '\\':
				c = v[i+1]
				i++
			}
		}
		b = append(b, c)
	}
	return string(b), true
}

// lookPath resolves cmd like a shell: as given when it contains a slash, else the first
// executable regular file named cmd in PATH.
func lookPath(cmd string) string {
	if indexByte(cmd, '/') >= 0 {
		return cmd
	}
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	for len(path) > 0 {
		dir := path
		if i := indexByte(path, ':'); i >= 0 {
			dir, path = path[:i], path[i+1:]
		} else {
			path = ""
		}
		if dir == "" {
			dir = "."
		}
		p := dir + "/" + cmd
		var st syscall.Stat_t
		if syscall.Stat(p, &st) == nil && st.Mode&syscall.S_IFMT == syscall.S_IFREG && st.Mode&0o111 != 0 {
			return p
		}
	}
	return ""
}
