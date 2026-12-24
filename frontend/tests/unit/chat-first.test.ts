import { describe, expect, it } from 'vitest';
import { chatSessionGroups, chatSessionStatus, needsChatAttention } from '$lib/chat-sessions';
import { chatToolGroups } from '$lib/chat-tools';
import { renderChatMarkdown } from '$lib/chat-markdown';
import { safeMarkdownHtml } from '$lib/markdown';
import type { Agent, RelayConnectionView } from '$lib/types';
import { makeAgent } from '../support/relay';

const agent = (relay: string, fields: Partial<Agent> = {}): Agent => makeAgent({ relay_id: relay, relay_label: relay, pane_id: `${relay}::p1`, raw_pane_id: 'p1', workspace_id: 'w1', cwd: '/code/demo', project: 'Demo', ...fields });
const connected = { status: 'connected', inventory: { state: 'ready' } } as RelayConnectionView;

describe('Chat-first presentation', () => {
  it('keeps sessions from different hosts distinct, filters by actual attention and marks offline sessions', () => {
    const a = agent('A', { status: 'blocked', attention_kind: 'question' });
    const b = agent('B', { status: 'working' });
    const connections = new Map([['A', connected], ['B', connected]]);
    const groups = chatSessionGroups([a, b], [], connections, 'DEMO', false);
    expect(groups).toHaveLength(2);
    expect(groups[0].key).not.toBe(groups[1].key);
    expect(chatSessionGroups([a,b], [], connections, '', true).flatMap(group => group.agents)).toEqual([a]);
    connections.delete('A');
    expect(needsChatAttention(a, connections)).toBe(false);
    expect(chatSessionStatus(a, connections).label).toBe('Offline');
    const shell = agent('C', { shell: true, status: 'terminal' });
    connections.set('C', connected);
    expect(chatSessionStatus(shell, connections)).toMatchObject({ shape: 'dash', tone: 'muted', label: 'Terminal' });
  });
  it('preserves question boundaries and original tool order', () => {
    const tools = ['Read', 'Bash', 'AskUserQuestion', 'Edit'].map(name => ({ name }));
    expect(chatToolGroups(tools).map(group => [group.question, group.items.map(item => item.index)])).toEqual([[false, [0,1]], [true, [2]], [false, [3]]]);
  });
  it('retains unchanged markdown nodes and copies only code contents', () => {
    const node = document.createElement('div');
    const source = 'First paragraph.\n\n```cpp\n  int a = 1;\n```';
    let copied = '';
    const copy = (text: string) => { copied = text; };
    const render = renderChatMarkdown(node, { html: safeMarkdownHtml(source), copy });
    const first = node.firstElementChild;
    const pre = node.querySelector('pre');
    render.update({ html: safeMarkdownHtml(source + '\n\nNew paragraph.'), copy });
    expect(node.firstElementChild).toBe(first);
    expect(node.querySelector('pre')).toBe(pre);
    node.querySelector<HTMLButtonElement>('button[data-chat-copy]')!.click();
    expect(copied).toBe('  int a = 1;');
    render.destroy();
  });
});
