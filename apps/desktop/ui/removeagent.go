package ui

import (
	"context"
	"errors"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Removing an agent: Remove on the row of an agent the person allowed, in
// Settings › Agents' Connected agents. An alert says what goes; the client
// then asks the gateway to remove the agent (internal/gateway/
// removeagent.go), which forgets what the person allowed it, stops what it
// does on the phones and asks the person again at its next connection, and
// reads the list again. An agent whose first connection waits for the
// person has no Remove, as it has no Change: its card refuses it. Nor has
// Automan's own agent, which the person starts and which is never asked
// about.

// agentRemover is the gateway's RemoveAgent.
type agentRemover interface {
	RemoveAgent(ctx context.Context, name string) error
}

// agentRemoval is Remove while Settings › Agents shows: the agent the
// alert asks about, and the agents being removed.
type agentRemoval struct {
	asking *mg.Signal[bool]
	name   *mg.Signal[string]
	busy   *mg.Set[string]
	// gone runs once an agent is removed.
	gone func(name string)
}

func newAgentRemoval(gone func(name string)) agentRemoval {
	return agentRemoval{asking: mg.NewSignal(false), name: mg.NewSignal(""), busy: mg.NewSet[string](), gone: gone}
}

// removeAgentButton is Remove on the row of an agent the person allowed.
func (a *app) removeAgentButton(rm agentRemoval, name string) {
	if _, ok := a.api.(agentRemover); !ok || name == gateway.BuiltinAgent {
		return
	}
	button(locales.SettingsAgentsRemove(), btnOpt{small: true}).Label(locales.SettingsAgentsRemoveLabel(name)).
		Disabled(func() bool { return rm.busy.Has(name) }).OnClick(func() {
		rm.name.Set(name)
		rm.asking.Set(true)
	}).Style(s.NoShrink(true))
}

// removeAgentDialog asks before removing the agent whose Remove was
// clicked. Cancel is the default: Remove is destructive.
func (a *app) removeAgentDialog(rm agentRemoval) {
	mg.AlertDialog(rm.asking, func() string { return locales.SettingsAgentsRemoveTitle(rm.name.Get()) },
		func() string { return locales.SettingsAgentsRemoveMessage(rm.name.Get()) },
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.SettingsAgentsRemove(), Destructive: true, OnClick: func() { a.removeAgent(rm, rm.name.Peek()) }})
}

// removeAgent removes an agent, then reads the list again. An agent the
// gateway no longer knows went meanwhile, which is what the person wanted.
func (a *app) removeAgent(rm agentRemoval, name string) {
	r, ok := a.api.(agentRemover)
	if !ok || rm.busy.PeekHas(name) {
		return
	}
	rm.busy.Add(name)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		err := r.RemoveAgent(ctx, name)
		if errors.Is(err, gateway.ErrUnknownAgent) {
			err = nil
		}
		a.post(func() {
			rm.busy.Delete(name)
			if err != nil {
				logf("automan: remove agent %s: %v", name, err)
				a.toast(locales.SettingsAgentsRemoveFailed(name, err.Error()))
				return
			}
			// It leaves the list at once, and what was being chosen for
			// it goes: should it come back, it starts afresh.
			l := a.agents.gw.Peek()
			l.List = slices.DeleteFunc(slices.Clone(l.List), func(ag gateway.AgentView) bool { return ag.Name == name })
			a.agents.gw.Set(l)
			if rm.gone != nil {
				rm.gone(name)
			}
			a.toast(locales.SettingsAgentsRemoveDone(name))
			a.agents.readGateway()
		})
	})
}
