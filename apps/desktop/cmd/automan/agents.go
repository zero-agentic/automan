package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zero-agentic/automan"
	"github.com/zero-agentic/automan/apps/desktop/ui"
	"github.com/zero-agentic/automan/assets"
	"github.com/zero-agentic/automan/internal/agents"
	"github.com/zero-agentic/automan/internal/api"
	"github.com/zero-agentic/automan/internal/mcp"
)

// agentSetup finds the agents on this computer and adds this Automan to them
// from Settings › Agents (internal/agents): copies of the files it changes,
// and the MCP bundle it opens in Claude Desktop, go in <data>/agents.
func agentSetup(dirs api.Dirs) *agents.Setup {
	s := &agents.Setup{
		Env: agents.SystemEnv(), Server: ui.AgentServer(), Skill: automan.Skill,
		Dir:    filepath.Join(dirs.Data, "agents"),
		Bundle: agents.BundleOptions{Version: version, Icon: assets.Icon256},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if tools, err := mcp.Tools(ctx, version); err == nil {
		s.Bundle.Tools = agents.BundleTools(tools)
	}
	return s
}

// refreshSkills brings the copies of Automan's skill that an older Automan
// installed in agents up to this Automan's text, as the app or the daemon
// starts: Automan updates often, and agents should read the guide of the
// Automan they start. Builds from source (version …-dev) and an Automan in a
// folder of its own (AUTOMAN_HOME: tests, a second copy) leave them alone, so
// a branch's draft of the guide does not replace the released one.
func refreshSkills(log *slog.Logger) {
	if strings.HasSuffix(version, "-dev") || os.Getenv(api.HomeEnv) != "" {
		return
	}
	s := &agents.Setup{Env: agents.SystemEnv(), Skill: automan.Skill}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	files, err := s.RefreshSkills(ctx)
	for _, f := range files {
		log.Info("agents: updated Automan's skill", "file", f)
	}
	if err != nil {
		log.Warn("agents: update Automan's skill", "err", err)
	}
}
