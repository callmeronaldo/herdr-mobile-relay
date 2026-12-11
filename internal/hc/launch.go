package hc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/0cv/herdr-mobile-relay/internal/herdr"
)

const (
	adoptionTimeout  = 5 * time.Second
	launchCheckDelay = 250 * time.Millisecond
	mobileShareLabel = "herdr.mobile-relay"
)

func (c *Client) nameAdoptedTab(tabID, name string) {
	_ = pollAdoption(context.Background(), time.Minute, func(ctx context.Context) error {
		return c.TabRename(ctx, tabID, name)
	})
}

func pollAdoption(ctx context.Context, timeout time.Duration, attempt func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := attempt(ctx); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

type adoptionNode struct {
	Content struct {
		Terminal string `json:"terminal"`
	} `json:"content"`
	Children []adoptionNode `json:"children"`
}

func (n adoptionNode) contains(terminalID string) bool {
	if n.Content.Terminal == terminalID {
		return true
	}
	for _, child := range n.Children {
		if child.contains(terminalID) {
			return true
		}
	}
	return false
}

func (c *Client) waitForAdoption(ctx context.Context, tabID, terminalID string) error {
	return pollAdoption(ctx, adoptionTimeout, func(ctx context.Context) error {
		raw, err := c.call(ctx, "doc.get", map[string]any{"name": "herdr-app"})
		if err != nil {
			return err
		}
		var doc struct {
			Value struct {
				Spaces []struct {
					Tabs []struct {
						ID   string       `json:"id"`
						Root adoptionNode `json:"root"`
					} `json:"tabs"`
				} `json:"spaces"`
			} `json:"value"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return err
		}
		for _, space := range doc.Value.Spaces {
			for _, tab := range space.Tabs {
				if tab.ID == tabID && tab.Root.contains(terminalID) {
					return nil
				}
			}
		}
		return invalidLayout()
	})
}

func launchID(prefix string) string {
	var id [16]byte
	rand.Read(id[:])
	return prefix + hex.EncodeToString(id[:])
}

func (c *Client) LaunchTerminal(ctx context.Context, argv []string, cwd, name, workspaceID, tabID string, waitReady bool) (*herdr.Pane, bool, error) {
	if len(argv) == 0 || !filepath.IsAbs(argv[0]) || !filepath.IsAbs(cwd) {
		return nil, false, errors.New("launch requires an absolute executable and cwd")
	}
	return c.launchTerminal(ctx, argv, cwd, name, workspaceID, tabID, waitReady)
}

func (c *Client) CreateShell(ctx context.Context, workspaceID, cwd, name string) (*herdr.CreateResult, error) {
	if !filepath.IsAbs(cwd) || name == "" {
		return nil, errors.New("terminal creation requires an absolute cwd and name")
	}
	pane, _, err := c.launchTerminal(ctx, nil, cwd, name, workspaceID, "", false)
	if err != nil {
		return nil, err
	}
	return &herdr.CreateResult{PaneID: pane.ID, TabID: pane.TabID, WorkspaceID: pane.WorkspaceID}, nil
}

func (c *Client) launchTerminal(ctx context.Context, argv []string, cwd, name, workspaceID, tabID string, waitReady bool) (*herdr.Pane, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if workspaceID == "" || workspaceID == "core" || strings.Contains(workspaceID, "/") {
		workspaceID = launchID("sp")
	}
	reuseTab := localLayoutID(tabID)
	if !reuseTab {
		tabID = launchID("tb")
	}
	labels := map[string]string{"herdr.space": workspaceID, "herdr.tab": tabID}
	params := map[string]any{
		"cwd": cwd, "name": name, "labels": labels,
		"keep": true, "no_parent": true, "wait": false,
	}
	if len(argv) > 0 {
		params["argv"] = argv
	} else {
		// Without argv, Core starts its configured local shell. The native
		// label keeps explicit sharing available before desktop tab adoption.
		labels[mobileShareLabel] = "[mobile] " + name
	}
	// A shared connection prevents applying one Core's PATH to a replacement Core.
	raw, err := c.withConnection(ctx, func(call coreCall) (json.RawMessage, error) {
		if len(argv) > 0 && filepath.Base(argv[0]) == "pi" {
			env, err := c.piEnvironment(call)
			if err != nil {
				return nil, err
			}
			if len(env) > 0 {
				params["env"] = env
			}
		}
		return call("terminal.run", params)
	})
	if err != nil {
		return nil, false, err
	}
	var launched terminal
	if err := json.Unmarshal(raw, &launched); err != nil {
		return nil, false, errors.Join(herdr.ErrDispatchedUnknown, err)
	}
	if !launched.listed() {
		if launched.State == "finished" && launched.Address != "" && !strings.Contains(launched.Address, "/") {
			pane := &herdr.Pane{ID: launched.Address, Name: name, Cwd: cwd, WorkspaceID: workspaceID, TabID: tabID}
			return pane, false, &herdr.AgentExitedError{ExitCode: launched.ExitCode}
		}
		return nil, false, errors.Join(herdr.ErrDispatchedUnknown, errors.New("launched terminal is not live"))
	}
	pane := c.pane(launched)
	if !waitReady {
		// shortcut: later exits may still look started; use Core readiness if it becomes available for all agents.
		timer := time.NewTimer(launchCheckDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return &pane, false, errors.Join(herdr.ErrDispatchedUnknown, ctx.Err())
		case <-timer.C:
		}
		if _, err := c.launchStatus(ctx, launched); err != nil {
			var exited *herdr.AgentExitedError
			if errors.As(err, &exited) {
				return &pane, false, err
			}
			return &pane, false, errors.Join(herdr.ErrDispatchedUnknown, err)
		}
	}
	if reuseTab {
		_ = c.waitForAdoption(ctx, tabID, pane.ID)
	} else if name != "" {
		go c.nameAdoptedTab(tabID, name)
	}
	if !waitReady {
		return &pane, false, nil
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		ready, err := c.launchStatus(ctx, launched)
		if err != nil {
			var exited *herdr.AgentExitedError
			if errors.As(err, &exited) {
				return &pane, false, err
			}
			return &pane, false, nil
		}
		if ready {
			return &pane, true, nil
		}
		select {
		case <-ctx.Done():
			return &pane, false, nil
		case <-ticker.C:
		}
	}
}

func (c *Client) launchStatus(ctx context.Context, launched terminal) (bool, error) {
	raw, err := c.terminalCall(ctx, "terminal.get", launched.Address, map[string]any{})
	if err != nil {
		return false, err
	}
	var current terminal
	if err := json.Unmarshal(raw, &current); err != nil {
		return false, err
	}
	if current.Address != launched.Address || current.CreatedMS != launched.CreatedMS || current.PID == nil || *current.PID != *launched.PID {
		return false, errors.New("launched terminal identity changed")
	}
	if current.State == "finished" {
		return false, &herdr.AgentExitedError{ExitCode: current.ExitCode}
	}
	if !current.listed() {
		return false, errors.New("launched terminal is not live")
	}
	return current.Reported && current.Status != nil && current.Status.State == "idle", nil
}
