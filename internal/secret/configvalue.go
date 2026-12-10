package secret

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// A config value, as pi resolves one (resolve-config-value.ts): "!command"
// runs the command in the shell and takes its output, once per process;
// anything else is a template where $VAR and ${VAR} are environment
// variables, from env first, "$$" is "$" and "$!" is "!".

var (
	envName       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	envNamePrefix = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*`)
)

// templatePart is text, or the name of an environment variable.
type templatePart struct {
	text, env string
}

func parseTemplate(config string) []templatePart {
	var parts []templatePart
	literal := func(s string) {
		if s == "" {
			return
		}
		if n := len(parts); n > 0 && parts[n-1].env == "" {
			parts[n-1].text += s
			return
		}
		parts = append(parts, templatePart{text: s})
	}
	for i := 0; i < len(config); {
		d := strings.IndexByte(config[i:], '$')
		if d < 0 {
			literal(config[i:])
			break
		}
		d += i
		literal(config[i:d])
		if d+1 < len(config) && (config[d+1] == '$' || config[d+1] == '!') {
			literal(config[d+1 : d+2])
			i = d + 2
			continue
		}
		if d+1 < len(config) && config[d+1] == '{' {
			end := strings.IndexByte(config[d+2:], '}')
			if end < 0 {
				literal("$")
				i = d + 1
				continue
			}
			end += d + 2
			if name := config[d+2 : end]; envName.MatchString(name) {
				parts = append(parts, templatePart{env: name})
			} else {
				literal(config[d : end+1])
			}
			i = end + 1
			continue
		}
		if name := envNamePrefix.FindString(config[d+1:]); name != "" {
			parts = append(parts, templatePart{env: name})
			i = d + 1 + len(name)
			continue
		}
		literal("$")
		i = d + 1
	}
	return parts
}

func lookupEnv(name string, env map[string]string) (string, bool) {
	if v := env[name]; v != "" {
		return v, true
	}
	if v := os.Getenv(name); v != "" {
		return v, true
	}
	return "", false
}

// ResolveConfigValue resolves config, and reports false when a command
// fails or prints nothing, or a variable is not set.
func ResolveConfigValue(ctx context.Context, config string, env map[string]string) (string, bool) {
	if strings.HasPrefix(config, "!") {
		return runCommand(ctx, config)
	}
	var b strings.Builder
	for _, p := range parseTemplate(config) {
		if p.env == "" {
			b.WriteString(p.text)
			continue
		}
		v, ok := lookupEnv(p.env, env)
		if !ok {
			return "", false
		}
		b.WriteString(v)
	}
	return b.String(), true
}

// unresolved says why config did not resolve.
func unresolved(config string, env map[string]string) string {
	if strings.HasPrefix(config, "!") {
		return "the command " + config[1:] + " failed or printed nothing"
	}
	var missing []string
	for _, p := range parseTemplate(config) {
		if _, ok := lookupEnv(p.env, env); p.env != "" && !ok {
			missing = append(missing, "$"+p.env)
		}
	}
	return "not set: " + strings.Join(missing, ", ")
}

// commands holds what each command printed, for the process's life.
var commands struct {
	sync.Mutex
	out map[string]commandResult
}

type commandResult struct {
	value string
	ok    bool
}

func runCommand(ctx context.Context, config string) (string, bool) {
	commands.Lock()
	defer commands.Unlock()
	if r, ok := commands.out[config]; ok {
		return r.value, r.ok
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd.exe", "/d", "/s", "/c", config[1:])
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", config[1:])
	}
	out, err := cmd.Output()
	v := strings.TrimSpace(string(out))
	r := commandResult{value: v, ok: err == nil && v != ""}
	if ctx.Err() == nil || err == nil {
		if commands.out == nil {
			commands.out = map[string]commandResult{}
		}
		commands.out[config] = r
	}
	return r.value, r.ok
}

// forgetCommand runs a command key again at its next use, as after it is
// saved again.
func forgetCommand(config string) {
	commands.Lock()
	defer commands.Unlock()
	delete(commands.out, config)
}
