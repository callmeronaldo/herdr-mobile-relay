import { expect, test } from '@playwright/test';
import { chooseMore } from '../support/journey-chrome';
import { commands, connectFedora, lastCommand, reply, replyToPaneRead, server, setAutoCommands } from '../support/journey-relay';

test('creates and opens an opted-in native terminal without an agent prompt', async ({ page }) => {
  await connectFedora(page, {
    capabilities: ['agent_launch', 'terminal_sessions', 'directory_browser', 'manual_terminal_input'],
  });
  await page.getByRole('button', { name: 'Start agent' }).click();
  const listing = await lastCommand(page, 'list_directories');
  await reply(page, listing, { current: { path: '/home/test/project', label: '~/project' }, parent: '/home/test', directories: [] });
  await page.getByRole('button', { name: 'New Terminal', exact: true }).click();
  await expect(page.getByLabel('Name')).toHaveValue('project-terminal');
  await expect(page.getByLabel('Initial task')).toHaveCount(0);
  await page.getByRole('button', { name: 'Create Terminal' }).click();
  const create = await lastCommand(page, 'terminal_create');
  expect(create).toMatchObject({ name: 'project-terminal', cwd: '/home/test/project' });
  expect(create).not.toHaveProperty('prompt');
  await reply(page, create, { pane_id: 'w1:p1' });
  await server(page, 0, { type: 'agents', agents: [{
    pane_id: 'w1:p1', terminal_id: 'shell-1', generation: 1, agent_session_id: '',
    shell: true, agent: '', status: 'terminal', name: 'project-terminal', project: 'project',
    cwd: '/home/test/project', tab_id: 'tab1', workspace_id: 'ws1',
  }] });
  await page.getByRole('button', { name: 'Open Terminal: project-terminal on Fedora' }).click();
  await replyToPaneRead(page, 'project $ ');
  await expect(page.getByRole('log')).toContainText('project $');
  await expect(page.getByLabel('Prompt', { exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Keyboard', exact: true }).click();
  const panel = page.locator('section[aria-label="Keyboard"]');
  await expect(panel).toBeVisible();
  // The mock relay never executes this text; inspect the explicit input frame.
  await replyToPaneRead(page, 'project $ ');
  await setAutoCommands(page, false);
  await panel.getByLabel('Terminal text').fill('echo ready');
  await panel.getByRole('button', { name: 'Send text', exact: true }).click();
  const input = await lastCommand(page, 'send_terminal_text');
  expect(input).toMatchObject({ text: 'echo ready', pane_id: 'w1:p1', target: { terminal_id: 'shell-1', generation: 1 } });
  await reply(page, input, {});
  await expect(panel).toContainText('Text delivered; Enter not sent.');
  expect((await commands(page)).filter(command => command.type === 'submit_prompt' || command.type === 'send_keys')).toHaveLength(0);
  await panel.getByRole('button', { name: 'Close', exact: true }).click();
  await chooseMore(page, 'Manage terminal');
  const dialog = page.getByRole('dialog', { name: 'Manage Terminal' });
  await expect(dialog.getByRole('button', { name: 'Clear Agent' })).toHaveCount(0);
  await expect(dialog.getByRole('button', { name: 'Close Terminal', exact: true })).toBeVisible();
});
