// Package spawn creates a tracked agent-manager session outside the
// interactive TUI. It is the same four-step contract the TUI's "new
// session" form uses (internal/ui: spawnSession, launchNewSession,
// buildLaunch) — resolve the launch command/env, create the tmux session,
// persist the store row, label it — extracted so a headless caller (the
// `spawn` CLI subcommand, or any external orchestrator) gets a real
// tracked session instead of a bare tmux pane the manager never learns
// about.
package spawn

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/hooks"
	"github.com/YoanWai/agent-manager/internal/mcpreg"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/tmux"
)

// Deps bundles the drivers a spawn needs. All are cheap to construct
// standalone (config.Load, tmux.New, store.Open, hooks.NewManager) — see
// main.go's run() for the reference bootstrap this mirrors.
type Deps struct {
	Cfg   config.Config
	Store *store.Store
	Tmux  *tmux.Driver
	Hooks *hooks.Manager
}

// Options mirrors the subset of the TUI's new-session form this headless
// path supports. Worktree creation is deliberately out of scope: a caller
// driving this programmatically (a pipeline coordinator) already manages
// its own worktrees and passes the resulting directory as Cwd.
type Options struct {
	Tool     string
	Name     string
	Cwd      string
	Group    string
	Prompt   string
	Provider string
	Model    string
}

// Session spawns a new tracked session and returns the row that was
// persisted. Name defaults to Tool when empty.
func Session(d Deps, opts Options) (store.Session, error) {
	tool, ok := d.Cfg.Tools[opts.Tool]
	if !ok {
		return store.Session{}, fmt.Errorf("unknown tool %q", opts.Tool)
	}
	if opts.Cwd == "" {
		return store.Session{}, errors.New("cwd is required")
	}
	if _, err := os.Stat(opts.Cwd); err != nil {
		return store.Session{}, fmt.Errorf("cwd: %w", err)
	}
	name := opts.Name
	if name == "" {
		name = opts.Tool
	}

	id := newID()
	base := tool.Command
	// Provider/model are appended before the prompt, as plain flags any
	// tool built on a CLI convention understands regardless of its
	// prompt-embedding style (positional, PromptFlag, or PromptMode=send).
	if opts.Provider != "" {
		base += " --provider " + tmux.ShellQuote(opts.Provider)
	}
	if opts.Model != "" {
		base += " --model " + tmux.ShellQuote(opts.Model)
	}
	base = withPrompt(tool, base, opts.Prompt)
	var pendingInputs []string
	if tool.PromptMode == "send" && opts.Prompt != "" {
		pendingInputs = append(pendingInputs, opts.Prompt)
	}
	commandLinePrompt := opts.Prompt
	if tool.PromptMode == "send" {
		commandLinePrompt = ""
	}

	sess := store.Session{
		ID:            id,
		Name:          name,
		Tool:          opts.Tool,
		Cwd:           opts.Cwd,
		Group:         opts.Group,
		Status:        status.Starting,
		PendingInputs: pendingInputs,
		LaunchPrompt:  commandLinePrompt,
	}
	if err := launch(d, sess, tool, base); err != nil {
		return store.Session{}, err
	}
	return sess, nil
}

// launch is internal/ui/sessionlaunch.go's launchNewSession, minus the
// worktree rollback (no worktree support here, see Options) and the
// UI-only tail (appending to the live model's row list) — this is a
// one-shot CLI invocation, not a running TUI.
func launch(d Deps, sess store.Session, tool config.Tool, baseCommand string) error {
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = time.Now()
	}
	if sess.LastStatusAt.IsZero() {
		sess.LastStatusAt = sess.CreatedAt
	}
	command, env, err := buildLaunch(d.Hooks, sess.Tool, tool, baseCommand, sess.ID)
	if err != nil {
		return err
	}
	// 0,0 skips explicit pane sizing (tmux.Create falls back to its 80x24
	// default); there is no preview panel driving a target size here.
	if err := d.Tmux.Create(sess.ID, sess.Cwd, command, env, 0, 0); err != nil {
		return err
	}
	if err := d.Store.CreateSession(sess); err != nil {
		_ = d.Tmux.Kill(sess.ID)
		_ = d.Hooks.Remove(sess.ID)
		return err
	}
	return d.Tmux.SetLabel(sess.ID, sessionLabel(sess.Group, sess.Name))
}

// buildLaunch is internal/ui/form.go's buildLaunch, verbatim.
func buildLaunch(hooksMgr *hooks.Manager, toolName string, tool config.Tool, baseCommand, id string) (string, map[string]string, error) {
	if err := hooksMgr.RemoveName(id); err != nil {
		return "", nil, err
	}
	env := map[string]string{hooks.EnvSessionID: id}
	command, err := mcpreg.Apply(mcpreg.Style(toolName, tool.MCP), mcpExecutable(), hooksMgr.Dir(), baseCommand, env)
	if err != nil {
		return "", nil, err
	}
	if tool.StatusSource != hooks.StatusSourceClaude {
		return command, env, nil
	}
	settingsPath, err := hooksMgr.EnsureSettings()
	if err != nil {
		return "", nil, err
	}
	if err := hooksMgr.Remove(id); err != nil {
		return "", nil, err
	}
	env[hooks.EnvStatusFile] = hooksMgr.StatusFile(id)
	return command + " --settings " + tmux.ShellQuote(settingsPath), env, nil
}

func mcpExecutable() string {
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	return "agent-manager"
}

// withPrompt is internal/ui/form.go's withPrompt, verbatim.
func withPrompt(tool config.Tool, command, prompt string) string {
	if prompt == "" || tool.PromptMode == "send" {
		return command
	}
	if tool.PromptFlag != "" {
		return command + " " + tool.PromptFlag + " " + tmux.ShellQuote(prompt)
	}
	return command + " " + tmux.ShellQuote(prompt)
}

func sessionLabel(group, name string) string {
	if group == "" {
		return name
	}
	return group + " · " + name
}

func newID() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405")))
	}
	return hex.EncodeToString(buf)
}
