package app

import (
	"github.com/0cv/herdr-mobile-relay/internal/agentkind"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
	"github.com/0cv/herdr-mobile-relay/internal/transport"
)

func (s *Server) handleConversationToolDetail(client *transport.ClientConn, inbound protocol.Inbound) {
	reply := s.reply(client, inbound.RequestID, inbound.Type, inbound.PaneID)
	agent, exists := s.state.Agent(inbound.PaneID)
	if !exists || agentkind.Of(agent.Agent) != agentkind.Pi || inbound.Target == nil || len(inbound.DetailRef) != 43 || validateExactPaneTarget(s.state, inbound, true) != nil {
		reply.fail("Tool detail is unavailable")
		return
	}
	data, ok := s.conversationToolDetails.Get(conversationScope(agent), inbound.DetailRef)
	if !ok {
		reply.fail("Tool detail expired. Reload this part of the history.")
		return
	}
	current, exists := s.state.Agent(inbound.PaneID)
	if !exists || !sameConversationTuple(agent, current) || validateExactPaneTarget(s.state, inbound, true) != nil || s.authorizeDeviceAction(client, protocol.ActionMetadata{Operation: inbound.Type, Class: protocol.ActionReadOnly}, "") != nil {
		reply.fail("Conversation changed while loading tool detail")
		return
	}
	reply.complete(data)
}
