package secret

import (
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// A config value, as pi resolves one (resolve-config-value.ts): "!command"
// runs the command in the shell and takes its output, once per process
// once it succeeds;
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

// commandTimeout bounds a command's run; commandWaitDelay is how long its
// output may stay open after it ended or was killed.
const (
	commandTimeout   = 10 * time.Second
	commandWaitDelay = time.Second
)

// commands holds what each command printed, for the process's life, and the
// runs in progress. Only successes are kept: a command that failed, such as
// a password manager's before it is unlocked, runs again at its next use.
var commands struct {
	sync.Mutex
	out     map[string]string
	running map[string]*commandRun
}

// commandRun is one run of a command; value and ok are set once done is
// closed.
type commandRun struct {
	done  chan struct{}
	value string
	ok    bool
}

// runCommand runs a "!command" once for all who ask while it runs.
func runCommand(ctx context.Context, config string) (string, bool) {
	commands.Lock()
	if v, ok := commands.out[config]; ok {
		commands.Unlock()
		return v, true
	}
	run, waiting := commands.running[config]
	if !waiting {
		run = &commandRun{done: make(chan struct{})}
		if commands.running == nil {
			commands.running = map[string]*commandRun{}
		}
		commands.running[config] = run
	}
	commands.Unlock()
	if waiting {
		select {
		case <-run.done:
			return run.value, run.ok
		case <-ctx.Done():
			return "", false
		}
	}

	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	out, err := runShell(ctx, config[1:])
	cancel()
	run.value = strings.TrimSpace(string(out))
	run.ok = err == nil && run.value != ""
	commands.Lock()
	// Unless forgetCommand dropped the run meanwhile.
	if commands.running[config] == run {
		delete(commands.running, config)
		if run.ok {
			if commands.out == nil {
				commands.out = map[string]string{}
			}
			commands.out[config] = run.value
		}
	}
	commands.Unlock()
	close(run.done)
	return run.value, run.ok
}

// forgetCommand runs a command key again at its next use, as after it is
// saved again.
func forgetCommand(config string) {
	commands.Lock()
	defer commands.Unlock()
	delete(commands.out, config)
	delete(commands.running, config)
}
