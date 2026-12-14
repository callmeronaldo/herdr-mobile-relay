package app

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/0cv/herdr-mobile-relay/internal/coordinator"
	"github.com/0cv/herdr-mobile-relay/internal/herdr"
	"github.com/0cv/herdr-mobile-relay/internal/noecho"
	"github.com/0cv/herdr-mobile-relay/internal/pibridge"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
	"github.com/0cv/herdr-mobile-relay/internal/transport"
)

func (s *Server) handlePiEditor(ctx context.Context, client *transport.ClientConn, inbound protocol.Inbound, admitted func()) *coordinator.CommandResult {
	result := &coordinator.CommandResult{RequestID: inbound.RequestID, Action: inbound.Type, PaneID: inbound.PaneID, Phase: "not_started", Error: "Pi editor is unavailable for this target"}
	agent, exists := s.state.Agent(inbound.PaneID)
	if !exists || !coordinator.PiEditorEligible(agent) || inbound.Target == nil || inbound.RequestID == "" || !piFrameKeysAllowed(inbound) {
		return result
	}
	targetBytes, err := json.Marshal(inbound.Target)
	if err != nil {
		return result
	}
	targetKey := string(targetBytes)
	current := func() error {
		if err := herdr.CheckDispatch(ctx); err != nil {
			return err
		}
		latest, ok := s.state.Agent(inbound.PaneID)
		if !ok || !sameSlashTarget(agent, latest) || !coordinator.PiEditorEligible(latest) {
			return errors.New("Pi editor target changed")
		}
		return nil
	}
	checkInput := func(checkCtx context.Context) error {
		if err := current(); err != nil {
			return err
		}
		read, err := s.herdrC.ReadPaneVisible(checkCtx, inbound.PaneID, 30, "text")
		if err != nil {
			return err
		}
		if _, hidden := noecho.Match(string(read.Content)); hidden {
			return errors.New("hidden input")
		}
		return current()
	}
	if inbound.Type == "get_pi_editor" {
		if checkInput(ctx) != nil {
			return result
		}
		identity, err := runtimePiPromptIdentity(ctx, s.herdrC, s.cfg.SocketPath, agent.PaneID, agent.SessionID)
		if err != nil {
			return result
		}
		response, _, err := pibridge.Editor(ctx, pibridge.PromptLease{Identity: identity, Connection: client.ID(), TargetKey: targetKey}, "", "", "")
		if err != nil {
			return result
		}
		after, err := runtimePiPromptIdentity(ctx, s.herdrC, s.cfg.SocketPath, agent.PaneID, agent.SessionID)
		if err != nil || identity != after || checkInput(ctx) != nil {
			return result
		}
		result.OK, result.Phase, result.Error = true, "completed", ""
		result.Data = map[string]any{"capability": pibridge.EditorCapability, "lease": response.PromptLease, "draft": *response.Draft, "revision": response.Revision}
		return result
	}
	var lease pibridge.PromptLease
	if json.Unmarshal(inbound.PiPromptLease, &lease) != nil || lease.Connection != client.ID() || lease.TargetKey != targetKey || lease.Pane != agent.PaneID || lease.Session != agent.SessionID || !pibridge.ValidEditorText(inbound.Text, false) {
		return result
	}
	return s.dispatcher.HandlePiEditor(ctx, inbound.RequestID, inbound.PaneID, admitted, func(effectCtx context.Context) *coordinator.CommandResult {
		if checkInput(effectCtx) != nil {
			return result
		}
		identity, err := runtimePiPromptIdentity(effectCtx, s.herdrC, s.cfg.SocketPath, agent.PaneID, agent.SessionID)
		if err != nil || identity != lease.Identity {
			return result
		}
		resolved, err := s.expandPromptAttachmentReferences("submit_prompt", inbound)
		if err != nil || !pibridge.ValidEditorText(resolved.Text, false) {
			result.Error = "One or more attachments are no longer available for this agent"
			return result
		}
		checked := herdr.WithDispatchCheck(effectCtx, func() error {
			if err := current(); err != nil {
				return err
			}
			latest, err := runtimePiPromptIdentity(effectCtx, s.herdrC, s.cfg.SocketPath, agent.PaneID, agent.SessionID)
			if err != nil || latest != identity {
				return errors.New("Pi process changed")
			}
			return nil
		})
		response, attempted, err := pibridge.Editor(checked, lease, inbound.RequestID, inbound.ExpectedRevision, resolved.Text)
		if errors.Is(err, pibridge.ErrEditorConflict) {
			result.Error = "The computer draft changed; review both drafts before sending"
			result.Data = map[string]any{"draft_conflict": true, "not_started": true}
			return result
		}
		if !attempted {
			return result
		}
		result.Phase, result.Error = "dispatched_unknown", "Pi send not confirmed"
		result.Data = map[string]any{"dispatched_unknown": true}
		if err == nil && response.Status == "submitted" {
			result.OK, result.Phase, result.Error = true, "completed", ""
			result.Data = nil
		} else if err == nil {
			result.OK, result.Phase, result.Error = true, "unconfirmed", ""
			result.Data = map[string]any{"sent_at": response.SentAt}
		}
		return result
	})
}
