<script lang="ts">
  import { tick } from 'svelte';
  import { renderChatMarkdown } from '$lib/chat-markdown';
  import { chatCopyEnabled, copyChatCode } from '$lib/chat-copy';
  import { chatToolGroups } from '$lib/chat-tools';
  import ChatToolGroup from '$components/chat/ChatToolGroup.svelte';
  import ToolPayload from '$components/ToolPayload.svelte';
  import ConversationToolCard from '$components/ConversationToolCard.svelte';
  import { fenceLanguage, fitsSyntaxBudget, loadCodeColours, type LoadSyntax } from '$lib/code-reading';
  import { isChosenOption, parseAskUserQuestion } from '$lib/conversation';
  import type { FileLinkContext } from '$lib/file-links';
  import { safeMarkdownHtml } from '$lib/markdown';
  import type { ConversationTool } from '$lib/types';
  import type { ConversationMessageViewState } from '$lib/conversation-message-state';

  function preserveTableScroll(node: HTMLElement, initial: ConversationMessageViewState) {
    let state = initial;
    let cleanups: Array<() => void> = [];
    const bind = () => {
      for (const cleanup of cleanups) cleanup();
      cleanups = [];
      const tables = [...node.querySelectorAll<HTMLElement>('.conversation-table')];
      for (let index = 0; index < tables.length; index += 1) {
        const table = tables[index];
        table.scrollLeft = state.tableOffsets[index] || 0;
        const save = () => { if (index < 16) state.tableOffsets[index] = Math.max(0, table.scrollLeft); };
        table.addEventListener('scroll', save, { passive: true });
        cleanups.push(() => table.removeEventListener('scroll', save));
      }
    };
    const observer = new MutationObserver(bind);
    observer.observe(node, { childList: true });
    bind();
    return {
      update(next: ConversationMessageViewState) {
        if (next === state) return;
        state = next;
        bind();
      },
      destroy() {
        observer.disconnect();
        for (const cleanup of cleanups) cleanup();
      },
    };
  }

  let {
    text,
    role,
    viewState,
    tools = [],
    provisional = false,
    loadSyntax,
    showDiffs = true,
    highlight = '',
    fileLinks,
    awaiting = null,
    collapseTools = false,
    loadToolDetail,
  }: {
    text: string;
    role?: string;
    viewState: ConversationMessageViewState;
    tools?: ConversationTool[];
    provisional?: boolean;
    loadSyntax?: LoadSyntax;
    showDiffs?: boolean;
    highlight?: string;
    fileLinks?: FileLinkContext | null;
    awaiting?: 'below' | 'elsewhere' | null;
    collapseTools?: boolean;
    loadToolDetail?: (ref: string, signal: AbortSignal) => Promise<ConversationTool>;
  } = $props();

  let markdownNode = $state<HTMLElement>();
  const markdown = $derived(safeMarkdownHtml(text, highlight, fileLinks, role, Boolean(loadSyntax) && !provisional && !highlight));
  $effect(() => {
    const node = markdownNode;
    if (!node || !markdown || !loadSyntax || provisional || highlight) return;
    const syntax = loadSyntax;
    let cancelled = false;
    let cleanup: (() => void) | undefined;
    void tick().then(() => {
      if (cancelled) return;
      const fences = [...node.querySelectorAll<HTMLElement>('pre > code[data-fence]')].flatMap((code) => {
        const language = fenceLanguage(code.dataset.fence || '');
        const text = code.textContent || '';
        return language && text && fitsSyntaxBudget(text) ? [{ code, text, language }] : [];
      });
      if (!fences.length) return;
      cleanup = loadCodeColours(node, syntax, scan => {
        for (const { code, text, language } of fences) {
          if (!node.contains(code)) continue;
          const fragment = document.createDocumentFragment();
          for (const token of scan(text, language)) {
            if (token.kind) {
              const span = document.createElement('span');
              span.className = `syntax-${token.kind}`;
              span.textContent = token.text;
              fragment.append(span);
            } else fragment.append(token.text);
          }
          code.replaceChildren(fragment);
        }
      });
    });
    return () => { cancelled = true; cleanup?.(); };
  });
</script>

{#if text}
  <div class="conversation-markdown" bind:this={markdownNode} use:renderChatMarkdown={{ html: markdown, copy: chatCopyEnabled ? copyChatCode : null }} use:preserveTableScroll={viewState}></div>
{/if}

{#snippet toolView(tool: ConversationTool, index: number)}
{@const asked = tool.name === 'AskUserQuestion' && tool.input ? parseAskUserQuestion(tool.input, tool.error ? '' : tool.output) : null}
{#if asked}
  {@const waiting = !tool.output && !tool.error}
  <section class="conversation-ask" class:error={tool.error} aria-label="Question from the agent">
    {#each asked as item, itemIndex (itemIndex)}
      <section class="conversation-question">
        {#if item.header || item.multiSelect}<h4>{item.header ? `${item.header}${item.multiSelect ? ' · multiple choice' : ''}` : 'Multiple choice'}</h4>{/if}
        <p><strong>{item.question}</strong></p>
        {#if item.options.length && !(waiting && awaiting === 'below')}
          <ul role="list">
            {#each item.options as option, optionIndex (optionIndex)}
              {@const chosen = isChosenOption(item, option.label)}
              <li class:chosen><span>{option.label}</span>{#if chosen}<span class="sr-only"> (selected)</span>{/if}{#if option.description}<small>{option.description}</small>{/if}</li>
            {/each}
          </ul>
        {/if}
        {#if item.answer !== undefined}<p class="conversation-answer">Answered: {item.answer}</p>{/if}
      </section>
    {/each}
    {#if asked.every((item) => item.answer !== undefined)}
      <!-- answers already shown beside their options -->
    {:else if tool.output}
      <ToolPayload label={tool.error ? 'Error' : 'Reply'} raw={tool.output} />
    {:else if waiting && awaiting === 'below'}
      <p role="status">Waiting for your answer below.</p>
    {:else if waiting && awaiting === 'elsewhere'}
      <p role="status">Waiting for an answer.</p>
    {:else}
      <p>No answer was recorded in this session log.</p>
    {/if}
    {#if tool.truncated}<p>Tool detail was truncated by the relay.</p>{/if}
  </section>
{:else}
  <ConversationToolCard {tool} {showDiffs} {loadToolDetail} diff={showDiffs ? tool.diff : undefined} {viewState} {provisional} {loadSyntax} cardKey={`${tool.id || tool.name}:${index}`} />
{/if}
{/snippet}

{#if tools.length}
  <div class="conversation-tools" aria-label="Tool activity">
    {#if collapseTools}
      {#each chatToolGroups(tools) as group (group.items[0].index)}
        {#if group.question}
          {@render toolView(group.items[0].tool, group.items[0].index)}
        {:else}
          <ChatToolGroup {group} {viewState}>
            {#each group.items as { tool, index } (`${tool.id || tool.name}:${index}`)}
              {@render toolView(tool, index)}
            {/each}
          </ChatToolGroup>
        {/if}
      {/each}
    {:else}
      {#each tools as tool, index (`${tool.id || tool.name}:${index}`)}
        {@render toolView(tool, index)}
      {/each}
    {/if}
  </div>
{/if}
