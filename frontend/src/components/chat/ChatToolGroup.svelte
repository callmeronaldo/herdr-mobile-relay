<script lang="ts">
  import { untrack, type Snippet } from 'svelte';
  import type { ChatToolGroup as ToolGroup } from '$lib/chat-tools';
  import type { ConversationMessageViewState } from '$lib/conversation-message-state';

  let { group, viewState, children }: { group: ToolGroup; viewState: ConversationMessageViewState; children: Snippet } = $props();
  const key = $derived(`chat-group:${group.items[0].index}`);
  let open = $state(untrack(() => viewState.openTools.has(key)));
  const failed = $derived(group.items.filter(({ tool }) => tool.error || tool.state === 'failed').length);
  function toggle(event: Event & { currentTarget: HTMLDetailsElement }) {
    open = event.currentTarget.open;
    if (open) viewState.openTools.add(key);
    else viewState.openTools.delete(key);
  }
</script>

<details class="chat-tool-group" class:error={failed > 0} {open} ontoggle={toggle}>
  <summary><span aria-hidden="true">›</span><strong>{group.items.length} tool {group.items.length === 1 ? 'call' : 'calls'}</strong>{#if failed}<small>{failed} failed</small>{:else if group.items.some(({ tool }) => tool.state === 'running')}<small>Running</small>{/if}</summary>
  {#if open}<div class="chat-tool-items">{@render children()}</div>{/if}
</details>
