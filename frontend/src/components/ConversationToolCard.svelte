<script lang="ts">
  import { untrack } from 'svelte';
  import { ToolDetailReader, type ToolDetailState } from '$lib/conversation-tool-detail';
  import CodeTokens from '$components/CodeTokens.svelte';
  import { fileLanguage, fitsSyntaxBudget, loadCodeColours, type LoadSyntax, type ScanCode } from '$lib/code-reading';
  import ToolPayload from '$components/ToolPayload.svelte';
  import type { ConversationMessageViewState } from '$lib/conversation-message-state';
  import type { ConversationEditDiff, ConversationTool } from '$lib/types';

  let { tool, diff, viewState, cardKey, provisional, loadSyntax, showDiffs = true, loadToolDetail }: {
    tool: ConversationTool;
    diff?: ConversationEditDiff;
    viewState: ConversationMessageViewState;
    cardKey: string;
    provisional: boolean;
    loadSyntax?: LoadSyntax;
    showDiffs?: boolean;
    loadToolDetail?: (ref: string, signal: AbortSignal) => Promise<ConversationTool>;
  } = $props();

  let open = $state(false);
  let detail = $state.raw<ToolDetailState>({ ref: '', pending: false });
  const reader = new ToolDetailReader(state => { detail = state; });
  const payload = $derived(tool.detailRef ? detail.tool : tool);
  const detailDiff = $derived(tool.detailRef ? (showDiffs ? detail.tool?.diff : undefined) : diff);
  function requestDetail() {
    if (tool.detailRef && loadToolDetail) void reader.read(tool.detailRef, loadToolDetail);
  }
  $effect(() => {
    if (!open) return;
    untrack(requestDetail);
    return () => reader.cancel();
  });
  const label = $derived(detailDiff?.kind === 'write' ? 'Written content' : 'Requested change');
  const fileName = $derived(diff?.path.split(/[\\/]/u).pop() || diff?.path);

  function preserveToolState(node: HTMLDetailsElement, initial: { state: ConversationMessageViewState; key: string }) {
    let current = initial;
    const restore = () => { open = node.open = current.state.openTools.has(current.key); };
    restore();
    const save = () => {
      open = node.open;
      if (node.open && current.state.openTools.size < 64) current.state.openTools.add(current.key);
      else if (!node.open) current.state.openTools.delete(current.key);
    };
    node.addEventListener('toggle', save);
    return {
      update(next: typeof initial) {
        if (next.state !== current.state || next.key !== current.key) { current = next; restore(); }
      },
      destroy() { save(); node.removeEventListener('toggle', save); },
    };
  }

  let scanner = $state<ScanCode | null>(null);
  let preview = $state<HTMLElement>();
  const language = $derived(open && !provisional && tool.state !== 'running' && detailDiff?.text
    && !detailDiff.truncated && fitsSyntaxBudget(detailDiff.text) ? fileLanguage(detailDiff.path) : undefined);
  $effect(() => {
    if (!language || !preview || !loadSyntax || scanner) return;
    return loadCodeColours(preview, loadSyntax, scan => { scanner = scan; });
  });
  const rows = $derived(open && detailDiff?.text ? detailDiff.text.split('\n').map(row => {
    const sign = row[0];
    const tone = sign === '+' ? 'diff-addition' : sign === '-' ? 'diff-deletion' : 'diff-hunk';
    const tokens = language && scanner && (sign === '+' || sign === '-') ? scanner(row.slice(1), language) : null;
    return { row, sign, tone, tokens };
  }) : []);
</script>

<details class:error={tool.error} use:preserveToolState={{ state: viewState, key: cardKey }}>
  <summary>
    <span aria-hidden="true">{tool.error ? '!' : '›'}</span>
    <strong>{tool.name}</strong>
    {#if tool.summary}<small class="edit-filename">{tool.summary}</small>{/if}
    {#if diff}
      <small class="edit-filename">{fileName}</small>
      <small class="edit-counts" aria-hidden="true">+{diff.added} / -{diff.removed}</small>
      <span class="sr-only">{diff.added} {diff.added === 1 ? 'line' : 'lines'} added, {diff.removed} {diff.removed === 1 ? 'line' : 'lines'} removed</span>
    {/if}
    <small>{tool.state || (tool.error ? 'failed' : tool.output ? 'completed' : 'called')}</small>
    {#if tool.parentId}<small>nested tool</small>{/if}
  </summary>
  {#if open}
    <div class="conversation-tool-detail">
      {#if tool.detailRef && detail.pending}
        <p role="status">Loading tool detail…</p>
      {:else if tool.detailRef && !payload}
        {#if detail.error}<p role="alert">{detail.error}</p>{/if}
        <button type="button" onclick={requestDetail}>Load tool detail</button>
      {:else if payload}
        {#if tool.detailRef && detail.ref !== tool.detailRef}
          <p role="status">Tool detail has changed. Showing the previously loaded snapshot.</p>
          <button type="button" onclick={requestDetail}>Refresh tool detail</button>
        {/if}
        {#if detailDiff}
          <section>
            <p class="edit-path">{detailDiff.path}</p>
            <h4>{label}</h4>
            <pre aria-label={label} bind:this={preview}>{#each rows as { row, sign, tone, tokens }, index (index)}<span class={`workspace-diff-line ${tone}`}>{#if tokens}{sign}<CodeTokens {tokens} />{:else}{row}{/if}</span>{/each}</pre>
            {#if detailDiff.truncated}<p>Diff truncated</p>{/if}
          </section>
        {:else if payload.input}
          <ToolPayload label="Input" raw={payload.input} />
        {/if}
        {#if payload.output}
          <ToolPayload label="Output" raw={payload.output} />
        {:else}
          <p>{payload.state === 'running' ? 'Waiting for tool output…' : 'No output was captured in this session log.'}</p>
        {/if}
        {#if payload.truncated}<p>Tool detail was truncated by the relay.</p>{/if}
      {/if}
    </div>
  {/if}
</details>

<style>
  .edit-filename { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .edit-counts { white-space: nowrap; }
  .edit-path { overflow-wrap: anywhere; margin: 0 0 .4rem; white-space: pre-wrap; }
</style>
