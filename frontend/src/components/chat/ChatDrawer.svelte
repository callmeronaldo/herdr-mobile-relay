<script lang="ts">
  import { tick } from 'svelte';
  import AppDialog from '$components/ui/AppDialog.svelte';
  import ChatSessions from './ChatSessions.svelte';
  import type { Agent, RelayWorkspace, RelayConnectionView } from '$lib/types';

  let { open = $bindable(false), agents, workspaces, connections, active, canLaunch, onopen, onlaunch, onhome, onsettings, onDismiss }: {
    open?: boolean;
    agents: Agent[];
    workspaces: RelayWorkspace[];
    connections: Map<string, RelayConnectionView>;
    active?: Agent | null;
    canLaunch: boolean;
    onopen: (agent: Agent) => void;
    onlaunch: () => void;
    onhome: () => void;
    onsettings: () => void;
    onDismiss: () => void;
  } = $props();
</script>

<AppDialog id="chat-drawer" title="Sessions" hideTitle bind:open {onDismiss}>
  <div class="chat-drawer-layout">
    <header class="chat-drawer-header">
      <strong>Sessions</strong>
      <button class="chat-icon" type="button" aria-label="Close sessions" onclick={() => { open = false; void tick().then(onDismiss); }}>
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18"/></svg>
      </button>
    </header>
    {#if canLaunch}<button class="chat-new-session" type="button" onclick={onlaunch}>＋ New agent</button>{/if}
    <div class="chat-drawer-scroll"><ChatSessions {agents} {workspaces} {connections} {active} {onopen} /></div>
    <footer class="chat-drawer-footer">
      <button type="button" onclick={onhome}>Session overview</button>
      <button type="button" onclick={onsettings}>Settings</button>
    </footer>
  </div>
</AppDialog>
