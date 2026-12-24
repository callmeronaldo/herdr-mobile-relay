package coordinator

import (
	"context"
	"strings"
	"time"

	"github.com/0cv/herdr-mobile-relay/internal/agentkind"
	"github.com/0cv/herdr-mobile-relay/internal/herdr"
	"github.com/0cv/herdr-mobile-relay/internal/noecho"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
)

func PiPromptEligible(agent *AgentState) bool {
	return agent != nil && agentkind.Of(agent.Agent) == agentkind.Pi && strings.EqualFold(strings.TrimSpace(agent.Status), "blocked") && (agent.AttentionKind == "" || agent.AttentionKind == "unknown") && agent.SessionID != ""
}

func PiEditorEligible(agent *AgentState) bool {
	return agent != nil && agentkind.Of(agent.Agent) == agentkind.Pi && agent.SessionID != "" && (!strings.Contains(strings.ToLower(agent.Status), "blocked") || agent.AttentionKind == "chat")
}

func (d *Dispatcher) HandlePiEditor(ctx context.Context, requestID, paneID string, admitted func(), send func(context.Context) *CommandResult) *CommandResult {
	const action = "send_pi_editor"
	req := d.newCommandRequest(time.Now(), requestID, paneID, protocol.Inbound{}, admitted)
	result := d.schedule(ctx, req, ScheduleOptions{Command: d.command(req, action, commandDeadline)}, EffectFunc(func(effectCtx context.Context, token WorkerToken) EffectResult {
		agent, ok := d.state.Agent(paneID)
		if !ok || !PiEditorEligible(agent) || d.paneSessionError(token) != nil {
			return EffectResult{Result: &CommandResult{RequestID: requestID, Action: action, PaneID: paneID, Phase: "not_started", Error: "Pi editor target changed"}}
		}
		return EffectResult{Result: send(effectCtx)}
	}))
	if result.OK && result.Phase == "completed" {
		d.activities.record(action, "sent", "Prompt sent", paneID, requestID)
		d.wake()
	}
	return result
}

func (d *Dispatcher) HandlePiPrompt(ctx context.Context, requestID, paneID string, admitted func(), send func(context.Context) *CommandResult) *CommandResult {
	const action = "send_pi_prompt_unconfirmed"
	req := d.newCommandRequest(time.Now(), requestID, paneID, protocol.Inbound{}, admitted)
	return d.schedule(ctx, req, ScheduleOptions{Command: d.command(req, action, commandDeadline)}, EffectFunc(func(effectCtx context.Context, token WorkerToken) EffectResult {
		reject := func(message string) EffectResult {
			return EffectResult{Result: &CommandResult{RequestID: requestID, Action: action, PaneID: paneID, Phase: "not_started", Error: message}}
		}
		agent, ok := d.state.Agent(paneID)
		if !ok || !PiPromptEligible(agent) {
			return reject("Pi prompt target is no longer blocked with unknown input")
		}
		read, err := d.herdr.ReadPaneVisible(effectCtx, paneID, 30, "text")
		if err != nil {
			return reject("Terminal input state could not be checked")
		}
		if _, secret := noecho.Match(string(read.Content)); secret {
			return reject("Hidden terminal input cannot be sent to Pi")
		}
		if err := herdr.CheckDispatch(effectCtx); err != nil {
			return reject("Pi prompt target changed")
		}
		return EffectResult{Result: send(effectCtx)}
	}))
}
