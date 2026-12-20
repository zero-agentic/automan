// Package home is Automan's folder on this computer, ~/.automan, as pi's
// is ~/.pi/agent: one root on every system, resolved once at start and
// passed down. Each path in it has a method here.
package home

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Env names another root, for tests and development only.
const Env = "AUTOMAN_HOME"

// Home is a root laid out as Automan's home.
type Home struct{ root string }

// Resolve is $AUTOMAN_HOME when set, else ~/.automan.
func Resolve() (Home, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return Home{}, err
	}
	root, err := resolve(os.Getenv(Env), user)
	if err != nil {
		return Home{}, err
	}
	return Home{root: root}, nil
}

func resolve(env, user string) (string, error) {
	if env == "" {
		return In(user).root, nil
	}
	if env == "~" {
		return user, nil
	}
	if rest, ok := strings.CutPrefix(env, "~/"); ok {
		env = filepath.Join(user, rest)
	} else if rest, ok := strings.CutPrefix(env, `~\`); ok && runtime.GOOS == "windows" {
		env = filepath.Join(user, rest)
	}
	return filepath.Abs(env)
}

// In is the home in dir, dir/.automan: the person's folder on a computer,
// the app's own folder on a phone.
func In(dir string) Home { return At(filepath.Join(dir, ".automan")) }

// At is a home rooted at root, an absolute path.
func At(root string) Home { return Home{root: filepath.Clean(root)} }

// Fake is the home of `--fake`: fake phones, apart from the real ones.
func (h Home) Fake() Home { return Home{root: filepath.Join(h.root, "fake")} }

// Ensure makes the root and the folders every process needs, private to
// the user.
func (h Home) Ensure() error {
	if h.root == "" {
		return errors.New("home: no root")
	}
	for _, dir := range []string{h.root, h.Run(), h.Cache(), h.Logs()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if runtime.GOOS != "windows" {
			if err := os.Chmod(dir, 0o700); err != nil {
				return err
			}
		}
	}
	excludeFromBackup(h.Run())
	excludeFromBackup(h.Cache())
	return nil
}

func (h Home) Root() string { return h.root }
func (h Home) join(parts ...string) string {
	return filepath.Join(append([]string{h.root}, parts...)...)
}
func (h Home) Settings() string              { return h.join("settings.json") }
func (h Home) Auth() string                  { return h.join("auth.json") }
func (h Home) Providers() string             { return h.join("providers.json") }
func (h Home) ModelLearned() string          { return h.join("model-learned.json") }
func (h Home) ModelUsage() string            { return h.join("model-usage.json") }
func (h Home) Rules() string                 { return h.join("rules.yaml") }
func (h Home) Apps() string                  { return h.join("apps.yaml") }
func (h Home) AgentToken() string            { return h.join("agent-token") }
func (h Home) PINs() string                  { return h.join("phones", "pins.json") }
func (h Home) NetworkPhones() string         { return h.join("phones", "network.json") }
func (h Home) PhoneIdentities() string       { return h.join("phones", "identities.json") }
func (h Home) CompanionManualPhones() string { return h.join("phones", "companion-manual.json") }
func (h Home) Agents() string                { return h.join("agents") }
func (h Home) Skills() string                { return h.join("skills") }
func (h Home) RPA() string                   { return h.join("rpa") }
func (h Home) Memory() string                { return h.join("memory.json") }
func (h Home) Datasets() string              { return h.join("datasets") }
func (h Home) Templates() string             { return h.join("templates.json") }
func (h Home) Schedules() string             { return h.join("schedules.json") }
func (h Home) Jobs() string                  { return h.join("jobs") }
func (h Home) Sessions() string              { return h.join("sessions") }
func (h Home) Workspaces() string            { return h.join("workspaces") }
func (h Home) History() string               { return h.join("history") }
func (h Home) Recordings() string            { return h.join("recordings") }
func (h Home) PhoneFiles() string            { return h.join("phone-files") }
func (h Home) Integrations() string          { return h.join("integrations") }
func (h Home) UI() string                    { return h.join("ui") }
func (h Home) Logs() string                  { return h.join("logs") }
func (h Home) AppLog() string                { return h.join("logs", "automan.log") }
func (h Home) DaemonLog() string             { return h.join("logs", "daemon.log") }
func (h Home) UpdateLog() string             { return h.join("logs", "update.log") }
func (h Home) Updates() string               { return h.join("updates") }
func (h Home) UpdateState() string           { return h.join("updates", "update.json") }
func (h Home) Cache() string                 { return h.join("cache") }
func (h Home) ADBCache() string              { return h.join("cache", "adb") }
func (h Home) WebDriverAgent() string        { return h.join("cache", "WebDriverAgent") }
func (h Home) DeveloperDiskImages() string   { return h.join("cache", "DeveloperDiskImages") }
func (h Home) Run() string                   { return h.join("run") }
func (h Home) WebConsole() string            { return h.join("webconsole") }
func (h Home) Lock() string                  { return h.join("run", "automan.lock") }
func (h Home) Socket() string                { return h.join("run", "automan.sock") }
func (h Home) HelperRuns() string            { return h.join("run", "HelperRuns") }
func (h Home) RestartMarker() string         { return h.join("run", "update-restarting") }
func (h Home) QuitMarker() string            { return h.join("run", "quit-by-person") }
func (h Home) OldHomeTold() string           { return h.join("run", "old-home-told") }

// The phones' core only (internal/standalone).
func (h Home) Runs() string              { return h.join("history", "runs.json") }
func (h Home) AgentsOnPhone() string     { return h.join("agents-on-phone.json") }
func (h Home) WirelessDebugging() string { return h.join("phones", "wireless-debugging") }
