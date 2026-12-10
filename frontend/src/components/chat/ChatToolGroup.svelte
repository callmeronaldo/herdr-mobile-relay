<script lang="ts">
  import { untrack, type Snippet } from 'svelte';
  import type { ChatToolGroup as ToolGroup } from '$lib/chat-tools';
  import type { ConversationMessageViewState } from '$lib/conversation-message-state';

  let { group, viewState, children }: { group: ToolGroup; viewState: ConversationMessageViewState; children: Snippet } = $props();
  const key = $derived(`chat-group:${group.items[0].index}`);
  let open = $state(untrack(() => viewState.openTools.has(key)));
  const failed = $derived(group.items.filter(({ tool }) => tool.error || tool.state === 'failed').length);
  const running = $derived(group.items.some(({ tool }) => tool.state === 'running'));
  const names = $derived([...new Set(group.items.map(({ tool }) => tool.name))].join(' · '));
  function toggle(event: Event & { currentTarget: HTMLDetailsElement }) {
    open = event.currentTarget.open;
    if (open) viewState.openTools.add(key);
    else viewState.openTools.delete(key);
  }
</script>

<details class="chat-tool-group" class:error={failed > 0} class:running {open} ontoggle={toggle}>
  <summary>
    <svg class="chat-tool-symbol" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="3"/><path d="m7 9 3 3-3 3m6 0h4"/></svg>
    <strong>{group.items.length} tool {group.items.length === 1 ? 'call' : 'calls'}</strong>
    <small class="chat-tool-names">{names}</small>
    {#if failed}<small class="chat-tool-state">{failed} failed</small>{:else if running}<small class="chat-tool-state">Running</small>{/if}
    <svg class="chat-tool-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m9 6 6 6-6 6"/></svg>
  </summary>
  {#if open}<div class="chat-tool-items">{@render children()}</div>{/if}
</details>
