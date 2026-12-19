<script lang="ts">
  import StatusMark from '$components/StatusMark.svelte';
  import { chatSessionGroups, chatSessionStatus, needsChatAttention } from '$lib/chat-sessions';
  import { homeAgentLabel, hostLabel } from '$lib/agents';
  import type { Agent, RelayWorkspace, RelayConnectionView } from '$lib/types';

  let { agents, workspaces, connections, active, onopen }: {
    agents: Agent[];
    workspaces: RelayWorkspace[];
    connections: Map<string, RelayConnectionView>;
    active?: Agent | null;
    onopen: (agent: Agent) => void;
  } = $props();
  let query = $state('');
  let attentionOnly = $state(false);
  const attentionCount = $derived(agents.filter(agent => needsChatAttention(agent, connections)).length);
  const groups = $derived(chatSessionGroups(agents, workspaces, connections, query, attentionOnly));
</script>

<div class="chat-sessions">
  <div class="chat-session-filter">
    <input type="search" placeholder="Search sessions" aria-label="Search sessions" bind:value={query} autocomplete="off" />
    {#if attentionCount || attentionOnly}
      <button class="chat-attention-filter" type="button" aria-pressed={attentionOnly} onclick={() => { attentionOnly = !attentionOnly; }}>
        Needs attention <span>{attentionCount}</span>
      </button>
    {/if}
  </div>
  {#each groups as group (group.key)}
    <section class="chat-workspace" aria-label={`${group.label} on ${group.host}`}>
      <h2>{group.label}<small>{group.host}</small></h2>
      {#each group.agents as agent (agent.pane_id)}
        {@const status = chatSessionStatus(agent, connections)}
        <button type="button" class="chat-session-row" aria-current={active?.pane_id === agent.pane_id ? 'page' : undefined}
          aria-label={`Open ${homeAgentLabel(agent)} on ${hostLabel(agent)}`} onclick={() => onopen(agent)}>
          <StatusMark {...status} label={undefined} />
          <span class="chat-session-text"><strong>{homeAgentLabel(agent)}</strong><small>{[agent.agent, status.label].filter(Boolean).join(' · ')}</small></span>
        </button>
      {/each}
    </section>
  {:else}
    <p class="chat-empty" role="status">{query.trim() ? 'No matching sessions.' : attentionOnly ? 'No sessions need attention.' : 'No sessions available.'}</p>
  {/each}
</div>
