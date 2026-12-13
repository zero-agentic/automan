// L1 and L2 checks evaluated against a phone through DeviceState.

package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

// DefaultPollInterval is how often EvaluateCheck re-checks while waiting for
// Check.Timeout.
const DefaultPollInterval = 250 * time.Millisecond

// CheckResult is the outcome of evaluating one Check.
type CheckResult struct {
	Check    spec.Check `json:"check"`
	Passed   bool       `json:"passed"`
	Detail   string     `json:"detail,omitempty"`
	Evidence string     `json:"evidence,omitempty"`
}

// checkUnlocked runs checks once the phone is unlocked, since a locked
// phone shows none of what they look for, and adds how long that took to
// waited. It waits on wait, the run's context, which a step's time does not
// cut short; the checks run on ctx, or on wait with timeout anew when the
// wait used up ctx's time.
func (e *Engine) checkUnlocked(wait, ctx context.Context, timeout time.Duration, rt Runtime, checks []spec.Check, waited *time.Duration) ([]CheckResult, bool) {
	expired := ctx.Err() != nil
	from := time.Now()
	err := rt.WaitUnlock(wait)
	*waited += time.Since(from)
	if err != nil {
		return []CheckResult{{Check: checks[0], Detail: "the phone stayed locked: " + err.Error()}}, false
	}
	if !expired && ctx.Err() != nil && wait.Err() == nil {
		ctx = wait
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(wait, timeout)
			defer cancel()
		}
	}
	return EvaluateChecks(ctx, rt, checks, e.poll(), e.VisualVerifier)
}

// EvaluateChecks runs every check in order and stops at the first failure,
// returning all results collected so far and whether all passed.
func EvaluateChecks(ctx context.Context, dev DeviceState, checks []spec.Check, poll time.Duration, visual VisualVerifier) ([]CheckResult, bool) {
	if len(checks) == 0 {
		return nil, true
	}
	results := make([]CheckResult, 0, len(checks))
	for _, c := range checks {
		r := EvaluateCheck(ctx, dev, c, poll, visual)
		results = append(results, r)
		if !r.Passed {
			return results, false
		}
	}
	return results, true
}

// EvaluateCheck evaluates c once, or polls until c passes or c.Timeout expires.
func EvaluateCheck(ctx context.Context, dev DeviceState, c spec.Check, poll time.Duration, visual VisualVerifier) CheckResult {
	if poll <= 0 {
		poll = DefaultPollInterval
	}
	deadline := time.Now().Add(c.Timeout)
	for {
		res := evaluateCheckOnce(ctx, dev, c, visual)
		if res.Passed || c.Timeout <= 0 || !time.Now().Before(deadline) {
			return res
		}
		wait := poll
		if rem := time.Until(deadline); rem < wait {
			wait = rem
		}
		select {
		case <-ctx.Done():
			return CheckResult{Check: c, Passed: false, Detail: ctx.Err().Error()}
		case <-time.After(wait):
		}
	}
}

func evaluateCheckOnce(ctx context.Context, dev DeviceState, c spec.Check, visual VisualVerifier) CheckResult {
	fail := func(format string, args ...any) CheckResult {
		return CheckResult{Check: c, Passed: false, Detail: fmt.Sprintf(format, args...)}
	}
	pass := func(detail string) CheckResult {
		return CheckResult{Check: c, Passed: true, Detail: detail}
	}
	withEvidence := func(res CheckResult, scr *screen.Screen, extra string) CheckResult {
		if c.Capture || c.Kind == spec.CheckVisualAssert {
			ev := screenEvidence(scr)
			if extra != "" {
				if ev != "" {
					ev += " · " + extra
				} else {
					ev = extra
				}
			}
			res.Evidence = ev
		}
		return res
	}

	switch c.Kind {
	case spec.CheckTransportUSB:
		tr := strings.TrimSpace(dev.Transport())
		if strings.EqualFold(tr, "usb") {
			return pass("device is connected over USB")
		}
		if tr == "" {
			tr = "unknown"
		}
		return fail("expected USB connection, got %q", tr)

	case spec.CheckAppInstalled, spec.CheckAppNotInstalled:
		apps, err := dev.InstalledApps(ctx)
		if err != nil {
			return fail("could not list installed apps: %v", err)
		}
		found := hasInstalledApp(apps, c.App)
		if c.Kind == spec.CheckAppInstalled {
			if found {
				return pass(fmt.Sprintf("app %q is installed", c.App))
			}
			return fail("app %q is not installed", c.App)
		}
		if !found {
			return pass(fmt.Sprintf("app %q is not installed", c.App))
		}
		return fail("app %q is still installed", c.App)

	case spec.CheckAppForeground:
		scr, err := dev.ObserveScreen(ctx)
		if err != nil {
			return fail("could not read screen: %v", err)
		}
		if scr == nil {
			return fail("no screen available")
		}
		if appMatches(scr.App, c.App) {
			return withEvidence(pass(fmt.Sprintf("foreground app is %s", scr.App.ID)), scr, "")
		}
		return withEvidence(fail("expected foreground app %q, got %q (%s)", c.App, scr.App.Name, scr.App.ID), scr, "")

	case spec.CheckTextShown, spec.CheckTextNotShown:
		scr, err := dev.ObserveScreen(ctx)
		if err != nil {
			return fail("could not read screen: %v", err)
		}
		phrases := checkPhrases(c)
		matchedPhrase := ""
		for _, p := range phrases {
			if len(screen.MatchElements(scr, p, c.Role)) > 0 {
				matchedPhrase = p
				break
			}
		}
		if c.Kind == spec.CheckTextShown {
			if matchedPhrase != "" {
				return withEvidence(pass(fmt.Sprintf("screen shows %q", matchedPhrase)), scr, "")
			}
			return withEvidence(fail("screen does not show %s", strings.Join(phrases, " / ")), scr, "")
		}
		if matchedPhrase == "" {
			return withEvidence(pass(fmt.Sprintf("screen does not show %s", strings.Join(phrases, " / "))), scr, "")
		}
		return withEvidence(fail("screen still shows %q", matchedPhrase), scr, "")

	case spec.CheckSwitchOn, spec.CheckSwitchOff:
		scr, err := dev.ObserveScreen(ctx)
		if err != nil {
			return fail("could not read screen: %v", err)
		}
		wantOn := c.Kind == spec.CheckSwitchOn
		ok, reason := screen.CheckSwitch(scr, c.Text, wantOn)
		if ok {
			return withEvidence(pass(fmt.Sprintf("switch %q matches expected state", c.Text)), scr, "")
		}
		return withEvidence(fail("%s", reason), scr, "")

	case spec.CheckVisualAssert:
		if visual == nil {
			return fail("visual_assert requires a configured visual verifier")
		}
		scr, err := dev.ObserveScreen(ctx)
		if err != nil {
			return fail("could not read screen for visual assertion: %v", err)
		}
		ok, conf, detail, err := visual(ctx, c.Prompt, scr)
		if err != nil {
			return withEvidence(fail("visual verifier error: %v", err), scr, "")
		}
		confTag := ""
		if strings.TrimSpace(conf) != "" {
			confTag = "confidence=" + strings.TrimSpace(conf)
		}
		if !ok {
			return withEvidence(fail("visual_assert failed: %s", detail), scr, confTag)
		}
		if strings.EqualFold(conf, "low") {
			return withEvidence(fail("visual_assert confidence too low: %s", detail), scr, confTag)
		}
		return withEvidence(pass(detail), scr, confTag)

	default:
		return fail("unsupported check kind %q", c.Kind)
	}
}

func checkPhrases(c spec.Check) []string {
	var out []string
	if strings.TrimSpace(c.Text) != "" {
		out = append(out, strings.TrimSpace(c.Text))
	}
	for _, a := range c.Any {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

func appMatches(app screen.App, want string) bool {
	w := strings.TrimSpace(want)
	if w == "" {
		return false
	}
	return strings.EqualFold(app.ID, w) || strings.EqualFold(app.Name, w)
}

func hasInstalledApp(apps []App, want string) bool {
	w := strings.TrimSpace(want)
	for _, a := range apps {
		if strings.EqualFold(a.ID, w) || strings.EqualFold(a.Name, w) {
			return true
		}
		for _, alias := range a.Aliases {
			if strings.EqualFold(alias, w) {
				return true
			}
		}
	}
	return false
}

func screenEvidence(scr *screen.Screen) string {
	if scr == nil {
		return ""
	}
	var parts []string
	app := strings.TrimSpace(scr.App.Name)
	if app == "" {
		app = strings.TrimSpace(scr.App.ID)
	}
	if app != "" {
		if scr.App.ID != "" && !strings.EqualFold(app, scr.App.ID) {
			parts = append(parts, fmt.Sprintf("app=%s (%s)", app, scr.App.ID))
		} else {
			parts = append(parts, "app="+app)
		}
	}
	var labels []string
	seen := map[string]bool{}
	for _, el := range scr.Elements {
		if el.Hidden {
			continue
		}
		lbl := strings.TrimSpace(el.Label)
		if lbl == "" || seen[lbl] {
			continue
		}
		seen[lbl] = true
		if len(lbl) > 32 {
			lbl = lbl[:32] + "…"
		}
		labels = append(labels, lbl)
		if len(labels) >= 5 {
			break
		}
	}
	if len(labels) > 0 {
		parts = append(parts, "visible=["+strings.Join(labels, ", ")+"]")
	}
	return strings.Join(parts, " · ")
}
