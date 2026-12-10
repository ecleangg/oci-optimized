// env-exec loads a secrets file into the environment and execs a command, so images without a
// shell (scratch, distroless) can take secrets from a file instead of the container config.
//
//	env-exec <command> [args...]
//
// The file is ENV_EXEC_FILE (default /run/secrets/app.env): KEY=VALUE lines, blank lines and #
// comments ignored, an optional `export ` prefix, values optionally wrapped in single or double
// quotes (double quotes understand \n, \", \\). Its values override the environment. A missing
// file is fine unless ENV_EXEC_REQUIRED=1. The command is looked up in PATH and replaces this
// process, so signals and the exit code are the command's own.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

var version = "dev"

const defaultFile = "/run/secrets/app.env"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: env-exec <command> [args...]")
		os.Exit(2)
	}
	if os.Args[1] == "--version" {
		fmt.Println("env-exec", version)
		return
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "env-exec:", err)
		os.Exit(127)
	}
}

func run(argv []string) error {
	path := os.Getenv("ENV_EXEC_FILE")
	if path == "" {
		path = defaultFile
	}
	f, err := os.Open(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && os.Getenv("ENV_EXEC_REQUIRED") != "1":
	case err != nil:
		return err
	default:
		vars, err := parse(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		for k, v := range vars {
			if err := os.Setenv(k, v); err != nil {
				return err
			}
		}
	}
	os.Unsetenv("ENV_EXEC_FILE")
	os.Unsetenv("ENV_EXEC_REQUIRED")

	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return err
	}
	return syscall.Exec(bin, argv, os.Environ())
}

func parse(r io.Reader) (map[string]string, error) {
	vars := map[string]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !validKey(key) {
			return nil, fmt.Errorf("line %d: expected KEY=VALUE", n)
		}
		val, err := unquote(strings.TrimSpace(val))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		vars[key] = val
	}
	return vars, sc.Err()
}

func validKey(k string) bool {
	if k == "" || (k[0] >= '0' && k[0] <= '9') {
		return false
	}
	for _, c := range k {
		if !(c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func unquote(v string) (string, error) {
	if len(v) < 2 {
		return v, nil
	}
	switch q := v[0]; {
	case q == '\'' && v[len(v)-1] == '\'':
		return v[1 : len(v)-1], nil
	case q == '"' && v[len(v)-1] == '"':
		var b strings.Builder
		s := v[1 : len(v)-1]
		for i := 0; i < len(s); i++ {
			if s[i] != '\\' || i == len(s)-1 {
				b.WriteByte(s[i])
				continue
			}
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case '"', '\\':
				b.WriteByte(s[i])
			default:
				b.WriteByte('\\')
				b.WriteByte(s[i])
			}
		}
		return b.String(), nil
	case q == '"' || q == '\'':
		return "", errors.New("unterminated quote")
	}
	return v, nil
}
