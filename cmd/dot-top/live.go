// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/sebastienrousseau/dot-top/internal/agents"
	"github.com/sebastienrousseau/dot-top/internal/alert"
	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/control"
	"github.com/sebastienrousseau/dot-top/internal/host"
	painter "github.com/sebastienrousseau/dot-top/internal/term"
	"github.com/sebastienrousseau/dot-top/internal/ui/screen"
)

// together is how long the screen waits after a reading for the others of the
// same second, to draw them all at once.
const together = 60 * time.Millisecond

// live shows the screen until a key or a signal ends it.
func live(o options, stdout, stderr io.Writer) int {
	watch, err := newAlerts()
	if err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	return onTerminal(stdout, stderr, func(ctx context.Context, p *painter.Painter, size func() (int, int)) error {
		v := &view{model: newScreen(), painter: p, size: size, alerts: watch}
		v.model.OnlyAgents(o.view == "agents")
		return v.run(ctx, os.Stdin)
	})
}

// onTerminal gives show the whole terminal, and gives it back after that.
func onTerminal(stdout, stderr io.Writer, show func(context.Context, *painter.Painter, func() (int, int)) error) int {
	out, isFile := stdout.(*os.File)
	if !isFile || !term.IsTerminal(int(out.Fd())) || !term.IsTerminal(int(os.Stdin.Fd())) { // #nosec G115 -- a descriptor is small
		logf(stderr, "dot-top: the live view needs a terminal; try 'dot-top --once' or 'dot-top report'\n")
		return exitUsage
	}
	before, err := term.MakeRaw(int(os.Stdin.Fd())) // #nosec G115 -- as above
	if err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	p := painter.NewPainter(out)
	restore := func() {
		_ = p.Stop() // the terminal is gone when this fails
		_ = term.Restore(int(os.Stdin.Fd()), before)
	}
	defer restore()
	if err := p.Start(); err != nil {
		return exitFailed
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	size := func() (int, int) {
		w, h, err := term.GetSize(int(out.Fd())) // #nosec G115 -- as above
		if err != nil {
			return 80, 24
		}
		return w, h
	}
	if err := show(ctx, p, size); err != nil {
		restore()
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// view joins the model with what feeds it.
type view struct {
	model   *screen.Model
	painter *painter.Painter
	size    func() (width, height int)
	alerts  *alerts
}

func (v *view) run(ctx context.Context, in io.Reader) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan collect.Result, 8)
	keys := make(chan string, 8)
	reports := make(chan []screen.Agent, 1)
	s, err := collect.NewScheduler(results, host.Collectors()...)
	if err != nil {
		return err
	}
	go s.Run(ctx)
	go readKeys(ctx, in, keys)
	go watchAgents(ctx, reports)
	spending := make(chan []alert.Alert, 1)
	go watchSpending(ctx, spending)
	return v.loop(ctx, feeds{results, reports, spending, keys})
}

// feeds are the channels that the loop reads.
type feeds struct {
	results  <-chan collect.Result
	reports  <-chan []screen.Agent
	spending <-chan []alert.Alert
	keys     <-chan string
}

// loop is the only one that touches the model and the screen.
func (v *view) loop(ctx context.Context, from feeds) error {
	resized := make(chan os.Signal, 1)
	notifyResize(resized)
	v.model.Resize(v.size())
	draw := time.NewTimer(0)
	var err error
	for err == nil {
		select {
		case <-ctx.Done():
			return nil
		case r := <-from.results:
			v.model.Take(r)
			draw.Reset(together)
		case a := <-from.reports:
			v.model.SetAgents(a)
			draw.Reset(together)
		case v.alerts.spending = <-from.spending:
			draw.Reset(together)
		case k, open := <-from.keys:
			if !v.key(k, open) {
				return nil
			}
			draw.Reset(0)
		case <-resized:
			v.model.Resize(v.size())
			v.painter.Forget()
			draw.Reset(0)
		case <-draw.C:
			v.model.SetAlerts(texts(v.alerts.look(v.model, time.Now())))
			err = v.painter.Draw(v.model.View())
		}
	}
	return err
}

// key returns false when the live view is to end: by a key, or because the
// terminal closed.
func (v *view) key(k string, open bool) bool {
	if !open || !v.model.Key(k) {
		return false
	}
	if r, ok := v.model.Wanted(); ok {
		v.fulfil(r)
	}
	return true
}

// actions are the answers of the menu.
var actions = map[string]control.Action{
	"end": control.End, "force": control.Force, "suspend": control.Suspend, "resume": control.Resume, "slow": control.Slow,
}

// fulfil does what was asked for and tells how it went.
func (v *view) fulfil(r screen.Request) {
	name := fmt.Sprintf("%s %d", r.Process.Name, r.Process.PID)
	if r.Do == "detail" {
		if lines := host.Detail(r.Process); lines != nil {
			v.model.ShowDetail(lines)
		} else {
			v.model.Tell(name + ": n/a, it has ended or this system has no details yet")
		}
		return
	}
	if err := control.Do(control.Target{PID: r.Process.PID, Start: r.Process.Start}, actions[r.Do]); err != nil {
		v.model.Tell(fmt.Sprintf("%s: %s: %v", name, r.Do, err))
		return
	}
	v.model.Tell(name + ": " + r.Do + ": done")
}

// readKeys sends what is typed, until the terminal closes.
func readKeys(ctx context.Context, in io.Reader, keys chan<- string) {
	defer close(keys)
	buf := make([]byte, 256)
	for {
		n, err := in.Read(buf)
		for _, k := range painter.Keys(buf[:n]) {
			select {
			case keys <- k:
			case <-ctx.Done():
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// folderOr is a tool's folder of settings: where a variable says, or in the
// home folder.
func folderOr(variable, name string) string {
	if f := os.Getenv(variable); f != "" {
		return f
	}
	return filepath.Join(os.Getenv("HOME"), name)
}

// watchAgents reads the agents' reports every other second.
func watchAgents(ctx context.Context, out chan<- []screen.Agent) {
	state, home := stateFolder(), os.Getenv("HOME")
	caches := &host.Caches{Claude: folderOr("CLAUDE_CONFIG_DIR", ".claude"), Codex: folderOr("CODEX_HOME", ".codex"), Gemini: filepath.Join(os.Getenv("HOME"), ".gemini")}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		sessions := host.Sessions(ctx, state, time.Now())
		select {
		case out <- agentsOf(sessions, caches.Of(sessions), home):
		case <-ctx.Done():
			return
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}

// short writes a folder in the home folder with ~.
func short(folder, home string) string {
	if home != "" && (folder == home || strings.HasPrefix(folder, home+"/")) {
		return "~" + folder[len(home):]
	}
	return folder
}

// agentsOf puts those that wait for a person first, then the latest.
func agentsOf(sessions []host.Session, caches map[string]agents.Health, home string) []screen.Agent {
	rank := map[string]int{"blocked": 0, "error": 1, "running": 2}
	order := func(state string) int {
		if n, ok := rank[state]; ok {
			return n
		}
		return len(rank)
	}
	slices.SortFunc(sessions, func(a, b host.Session) int {
		if d := order(a.State) - order(b.State); d != 0 {
			return d
		}
		return b.Time.Compare(a.Time)
	})
	out := make([]screen.Agent, 0, len(sessions))
	for _, s := range sessions {
		a := screen.Agent{Tool: s.Agent, State: s.State, Path: s.Cwd, Folder: short(s.Cwd, home), Since: s.Time}
		if h, ok := caches[s.ID]; ok {
			a.Cache = &screen.Cache{Model: h.Model, Context: h.Context, Hit: h.Hit, Miss: h.Miss, MissAt: h.MissAt}
		}
		out = append(out, a)
	}
	return out
}
