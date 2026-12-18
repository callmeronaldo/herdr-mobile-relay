import { expect, test } from '@playwright/test';
import { chooseMore } from '../support/journey-chrome';
import { captureClipboard, copiedText } from '../support/journey-device';
import { connectFedora, server, setConversationFixture } from '../support/journey-relay';

test('Chat-first reads full prose, collects tools, copies code and navigates existing sessions', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('herdr_default_agent_view', 'conversation');
    localStorage.setItem('herdr-conversation-view', 'chat');
  });
  await captureClipboard(page);
  await connectFedora(page, { capabilities: ['conversation_history', 'attention_classification', 'structured_questions', 'slash_commands'] });
  await setConversationFixture(page, { entries: [
    { id: 'user', role: 'user', text: 'Review this project.', timestamp: '' },
    { id: 'progress', role: 'assistant', text: 'Progress paragraph.', timestamp: '', tools: [{ id: 'read', name: 'Read', input: 'example.cpp', output: 'completed' }] },
    { id: 'answer', role: 'assistant', text: 'Final paragraph.\n\n```cpp\n  int x = 1;\n```', timestamp: '' },
  ], total: 3 });
  await server(page, 0, { type: 'agents', agents: [
    { pane_id: 'w1:p1', status: 'idle', project: 'Review', agent: 'pi', server_session_id: 'session-1', terminal_id: 'terminal-1', generation: 1, conversation_history_available: true },
    { pane_id: 'w2:p1', status: 'idle', project: 'Second', agent: 'pi', server_session_id: 'session-1', terminal_id: 'terminal-2', generation: 1, conversation_history_available: true },
  ] });
  await page.getByRole('button', { name: 'Open Review on Fedora' }).click();
  await expect(page.getByText('Progress paragraph.')).toBeVisible();
  await expect(page.getByText('Final paragraph.')).toBeVisible();
  const group = page.locator('.chat-tool-group');
  await expect(group).toHaveCount(1);
  await expect(group).not.toHaveAttribute('open', '');
  await group.locator('summary').click();
  await expect(group).toHaveAttribute('open', '');
  await page.getByRole('button', { name: 'Copy cpp block' }).click();
  await expect.poll(() => copiedText(page)).toBe('  int x = 1;');
  await page.getByRole('button', { name: 'Open sessions' }).click();
  const drawer = page.getByRole('dialog', { name: 'Sessions' });
  await expect(drawer).toBeVisible();
  await drawer.getByRole('button', { name: 'Open Second on Fedora' }).click();
  await expect(drawer).toBeHidden();
  await expect(page.getByRole('banner').getByRole('heading')).toHaveText('Second');
  await chooseMore(page, 'Terminal view');
  await expect(page.getByRole('button', { name: 'Conversation history' })).toBeVisible();
});

test('Chat-first keeps consecutive tools compact and Chinese prose readable on narrow phones', async ({ page }, testInfo) => {
  await page.addInitScript(() => {
    localStorage.setItem('herdr_default_agent_view', 'conversation');
    localStorage.setItem('herdr-conversation-view', 'chat');
    localStorage.setItem('herdr_theme', 'nord');
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await connectFedora(page, { capabilities: ['conversation_history'] });
  const tools = (id: string, count: number) => Array.from({ length: count }, (_, i) => ({ id: `${id}-${i}`, name: 'Read', input: 'src/example.ts', output: 'completed' }));
  await setConversationFixture(page, { entries: [
    { id: 'user', role: 'user', text: '请检查本次版本的测试结果，并给出部署建议。', timestamp: '' },
    { id: 'tool-1', role: 'assistant', text: '', tools: tools('one', 1), timestamp: '' },
    { id: 'progress', role: 'assistant', text: '正在核对构建结果及移动端会话加载情况。', timestamp: '' },
    { id: 'tool-2', role: 'assistant', text: '', tools: tools('two', 5).map((tool, i) => ({ ...tool, name: ['Read', 'Edit', 'Bash'][i % 3] })), timestamp: '' },
    { id: 'tool-3', role: 'assistant', text: '', tools: tools('three', 3).map((tool, i) => ({ ...tool, name: 'Bash', state: i === 0 ? 'failed' : 'completed' })), timestamp: '' },
    { id: 'answer', role: 'assistant', text: '## 验证结果\n\n**新版已通过主要回归测试。**\n\n| 检查项 | 结果 |\n| --- | --- |\n| 后端测试 | 全部通过 |\n| 移动端界面 | 布局与交互正常 |\n| 发布资源 | 完整性校验通过 |\n\n### 下一步\n\n在手机上检查连续输出与断线恢复。\n\n```bash\nherdr-mobile-relay version\n```', timestamp: '' },
  ], total: 6 });
  await server(page, 0, { type: 'agents', agents: [{ pane_id: 'w1:p1', status: 'idle', project: 'Version review', agent: 'pi', server_session_id: 'session-1', terminal_id: 'terminal-1', generation: 1, conversation_history_available: true }] });
  await page.getByRole('button', { name: 'Open Version review on Fedora' }).click();
  await expect(page.getByText('新版已通过主要回归测试。')).toBeVisible();
  await expect(page.locator('.chat-tool-group')).toHaveCount(3);
  await expect(page.locator('.chat-agent-label')).toHaveCount(1);
  await expect(page.locator('[data-conversation-entry-id="tool-2"] .chat-tool-names')).toHaveText('Read · Edit · Bash');
  await expect(page.locator('[data-conversation-entry-id="tool-3"] .chat-tool-state')).toHaveText('1 failed');
  const list = page.locator('.conversation-list');
  await list.evaluate(element => { element.scrollTop = 0; });
  await page.screenshot({ path: testInfo.outputPath('chat-preview.png'), animations: 'disabled' });
  for (const theme of ['dark', 'light']) {
    await page.evaluate(value => { document.documentElement.dataset.theme = value; }, theme);
    await page.screenshot({ path: testInfo.outputPath(`chat-${theme}.png`), animations: 'disabled' });
  }
  const stack = page.locator('[data-conversation-entry-id="tool-2"]');
  const next = page.locator('[data-conversation-entry-id="tool-3"]');
  expect((await next.boundingBox())!.y - ((await stack.boundingBox())!.y + (await stack.boundingBox())!.height)).toBeLessThanOrEqual(8);
  for (const width of [320, 390, 430]) {
    await page.setViewportSize({ width, height: 844 });
    const layout = await page.evaluate(() => {
      const composer = document.querySelector('.chat-composer .term-input')!.getBoundingClientRect();
      const table = document.querySelector('.conversation-table')!;
      const user = document.querySelector('.chat-turn.conversation-user .conversation-markdown')!.getBoundingClientRect();
      const copy = document.querySelector('.chat-turn.conversation-user .copy-conversation-markdown')!.getBoundingClientRect();
      const field = document.querySelector('.chat-composer .composer-field')!.getBoundingClientRect();
      const send = document.querySelector('.chat-composer .chat-send')!.getBoundingClientRect();
      return { overflow: document.documentElement.scrollWidth > innerWidth, composerFits: composer.right <= innerWidth + 1, tableFits: table.scrollWidth <= table.clientWidth + 1, copyFits: copy.x >= 0 && copy.right <= user.left, stacked: field.bottom <= send.top + 1 && field.width >= composer.width - 24 };
    });
    expect(layout).toEqual({ overflow: false, composerFits: true, tableFits: true, copyFits: true, stacked: true });
  }
  await stack.locator('summary').click();
  await expect(stack.locator('.chat-tool-group')).toHaveAttribute('open', '');
});
