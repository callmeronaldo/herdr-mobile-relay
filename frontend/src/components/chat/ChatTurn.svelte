<script lang="ts">
  import ConversationMessage from '$components/ConversationMessage.svelte';
  import { relayStore } from '$lib/store';
  import { targetRefForAgent } from '$lib/resource-id';
  import ConversationMessageActions from '$components/ConversationMessageActions.svelte';
  import type { LoadSyntax } from '$lib/code-reading';
  import type { ConversationMessageViewState } from '$lib/conversation-message-state';
  import type { FileLinkContext } from '$lib/file-links';
  import type { Agent, ConversationEntry } from '$lib/types';

  let { entry, agent, agentName, viewState, showDiffs, loadSyntax, highlight, fileLinks, awaiting, compact, showAuthor = false }: {
    entry: ConversationEntry;
    agent: Agent;
    agentName: string;
    viewState: ConversationMessageViewState;
    showDiffs: boolean;
    loadSyntax?: LoadSyntax;
    highlight: string;
    fileLinks: FileLinkContext | null;
    awaiting: 'below' | 'elsewhere' | null;
    compact: boolean;
    showAuthor?: boolean;
  } = $props();
  const timestamp = $derived.by(() => {
    const value = new Date(entry.timestamp);
    return Number.isNaN(value.getTime()) ? '' : value.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
  });
  const provisional = $derived(entry.id.startsWith('live:'));
  const author = $derived(entry.kind === 'notice' ? 'Extension notice' : entry.kind === 'compaction' ? 'Context compaction' : entry.role === 'user' ? 'You' : agentName);
</script>

<article class="conversation-entry" class:chat-turn={compact}
  class:chat-tool-only={compact && entry.role === 'assistant' && !entry.kind && !entry.text.trim() && Boolean(entry.tools?.length)}
  class:conversation-user={entry.role === 'user'} class:conversation-notice={entry.kind === 'notice'}
  class:conversation-reply={entry.role === 'assistant' && !entry.kind && entry.text.trim()}
  data-conversation-entry-id={entry.id}>
  {#if !compact || entry.kind}
    <header>
      <strong>{author}</strong>
      <span class="conversation-entry-actions">
        {#if timestamp}<time datetime={entry.timestamp}>{timestamp}</time>{/if}
        {#if !compact}<ConversationMessageActions {entry} {agent} {agentName} />{/if}
      </span>
    </header>
  {:else if showAuthor && entry.role === 'assistant'}
    <div class="chat-agent-label">
      <span class="chat-agent-mark" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m5 7 5 5-5 5m8 0h6"/></svg></span>
      <strong>{agent.agent || 'Agent'}</strong>
    </div>
  {:else}
    <span class="sr-only">{author}</span>
  {/if}
  {#key JSON.stringify(targetRefForAgent(agent))}
  <ConversationMessage loadToolDetail={(ref, signal) => relayStore.getConversationToolDetail(agent, ref, signal)} role={entry.role} {viewState} text={entry.text} tools={entry.tools} {showDiffs} {loadSyntax} {provisional} {highlight} {fileLinks} {awaiting} collapseTools={compact} />
  {/key}
  {#if compact && entry.text.trim() && !provisional}
    <footer class="chat-turn-actions"><ConversationMessageActions {entry} {agent} {agentName} includeCode={false} compact /></footer>
  {/if}
  {#if provisional}<small>Live · not saved yet</small>{/if}
  {#if entry.truncated}<small>Long turn truncated by the relay.</small>{/if}
</article>
