package coordinator

import (
	"context"
	"strings"

	"github.com/0cv/herdr-mobile-relay/internal/herdr"
)

const mobileTerminalPrefix = "[mobile] "

// Only explicitly shared tabs are eligible. Plugin and other unrelated panes
// must not become remotely visible just because they aren't detected agents.
func (p *Poller) sessionPanes(agents []herdr.Pane, topology herdr.TopologySnapshot) []herdr.Pane {
	if !p.terminalSessions {
		return agents
	}
	result := herdr.AgentPanes(agents)
	seen := make(map[string]bool, len(result))
	for _, pane := range result {
		seen[pane.ID] = true
	}
	tabs := make(map[string]herdr.Tab, len(topology.Tabs))
	for _, tab := range topology.Tabs {
		if strings.HasPrefix(tab.Label, mobileTerminalPrefix) && strings.TrimSpace(strings.TrimPrefix(tab.Label, mobileTerminalPrefix)) != "" {
			tabs[tab.ID] = tab
		}
	}
	for _, pane := range topology.Panes {
		if seen[pane.ID] || pane.ID == "" || pane.TerminalID == "" || pane.Agent != "" || pane.WorkspaceID == "" {
			continue
		}
		name := mobileShareName(pane.MobileLabel)
		if name == "" {
			if tab, shared := tabs[pane.TabID]; shared && tab.WorkspaceID == pane.WorkspaceID {
				name = mobileShareName(tab.Label)
			}
		}
		if name == "" {
			continue
		}
		pane.Name = name
		pane.Status = "terminal"
		pane.Session = herdr.AgentSession{}
		pane.StateChangeSeq = 0
		result = append(result, pane)
		seen[pane.ID] = true
	}
	return result
}

func mobileShareName(label string) string {
	if !strings.HasPrefix(label, mobileTerminalPrefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(label, mobileTerminalPrefix))
}

func (d *Dispatcher) HandleTerminalCreate(ctx context.Context, requestID, workspaceID, cwd, name string) *CommandResult {
	const action = "terminal_create"
	name = strings.TrimSpace(name)
	if !agentNamePattern.MatchString(name) {
		return d.fail(requestID, action, "", "Use a lowercase terminal name with up to 32 letters, numbers, underscores or dashes")
	}
	if d.lifecycle == nil {
		return d.fail(requestID, action, "", "Terminal creation is unavailable")
	}
	resolved, err := d.lifecycle.ResolveCwd(cwd)
	if err != nil {
		return d.fail(requestID, action, "", err.Error())
	}
	return d.mutateTopology(ctx, requestID, topologyMutation{
		action:  action,
		timeout: workspaceCommandDeadline,
		status:  "created",
		run: func(commandCtx context.Context) (topologyDone, error) {
			if workspaceID != "" {
				if _, result := d.workspaceTarget(requestID, action, workspaceID); result != nil {
					return topologyDone{result: result}, nil
				}
			}
			var created *herdr.CreateResult
			var err error
			if creator, ok := d.herdr.(interface {
				CreateShell(context.Context, string, string, string) (*herdr.CreateResult, error)
			}); ok {
				created, err = creator.CreateShell(commandCtx, workspaceID, resolved, name)
			} else {
				created, err = d.lifecycle.createTarget(commandCtx, workspaceID, mobileTerminalPrefix+name, resolved)
			}
			if err != nil {
				return topologyDone{}, err
			}
			if created.TabID == "" || created.PaneID == "" {
				return topologyDone{}, herdr.ErrCreatedTargetUnknown
			}
			return topologyDone{
				summary: "Created terminal " + name,
				data: map[string]any{
					"workspace_id": created.WorkspaceID,
					"pane_id":      created.PaneID,
					"tab_id":       created.TabID,
					"cwd":          resolved,
					"name":         name,
				},
			}, nil
		},
	})
}
