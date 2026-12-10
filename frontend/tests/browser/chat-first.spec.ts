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
