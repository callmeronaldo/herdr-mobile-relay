import { agentSearchText, workspaceGroups, type WorkspaceGroup } from './workspaces';
import { agentStatusGroup, agentStatusMarks } from './agents';
import type { Agent, RelayConnectionView, RelayWorkspace } from './types';

export function chatSessionStatus(agent: Agent, connections: ReadonlyMap<string, RelayConnectionView>) {
  const connection = connections.get(agent.relay_id);
  if (connection?.status !== 'connected') return { shape: 'dash', tone: 'muted', label: 'Offline' } as const;
  if (connection.inventory.state !== 'ready') return { shape: 'dash', tone: 'muted', label: 'Inventory unavailable' } as const;
  return agent.shell ? { ...agentStatusMarks.other, label: 'Terminal' } : agentStatusMarks[agentStatusGroup(agent)];
}

export function needsChatAttention(agent: Agent, connections: ReadonlyMap<string, RelayConnectionView>): boolean {
  const connection = connections.get(agent.relay_id);
  const status = agentStatusGroup(agent);
  return connection?.status === 'connected' && connection.inventory.state === 'ready'
    && (status === 'blocked' || status === 'attention');
}

export function chatSessionGroups(agents: Agent[], workspaces: RelayWorkspace[], connections: ReadonlyMap<string, RelayConnectionView>, query: string, attentionOnly: boolean): Pick<WorkspaceGroup, 'key' | 'label' | 'host' | 'agents'>[] {
  const needle = query.trim().toLocaleLowerCase();
  return workspaceGroups(agents, workspaces).flatMap(group => {
    const groupMatches = `${group.label} ${group.host} ${group.cwd}`.toLocaleLowerCase().includes(needle);
    const visible = group.agents.filter(agent =>
      (!attentionOnly || needsChatAttention(agent, connections))
      && (groupMatches || agentSearchText(agent).includes(needle)));
    return visible.length ? [{ key: group.key, label: group.label, host: group.host, agents: visible }] : [];
  });
}
