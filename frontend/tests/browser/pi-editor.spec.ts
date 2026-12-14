import { expect, test } from '@playwright/test';
import { saveDeviceCredential } from '../support/journey-device';
import { boot, commands, composerTarget, fedora, handshake, lastCommand, reply, replyToPaneRead, server, setAutoCommands, socketCount } from '../support/journey-relay';

for (const conflict of [false, true]) test(`loads the desktop Pi draft and ${conflict ? 'preserves a conflicting edit' : 'submits the reviewed text'}`, async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('herdr_default_agent_view', 'terminal'));
  await boot(page, [fedora]);
  await expect.poll(() => socketCount(page)).toBe(1);
  await saveDeviceCredential(page, { id: 'synthetic-controller', deviceId: 'synthetic-controller', secret: 'C'.repeat(43), role: 'controller' });
  await setAutoCommands(page, false);
  await handshake(page, 0, { capabilities: ['pi_editor', 'secret_input'], inventory: { state: 'ready' } });
  const target = { ...composerTarget, agent_session_id: 'editor-pi' };
  await server(page, 0, { type: 'agents', agents: [{ ...target, status: 'idle', project: 'Editor Pi', agent: 'pi' }] });
  await page.getByRole('button', { name: 'Open Editor Pi on Fedora' }).click();
  await replyToPaneRead(page, 'Pi editor');
  const snapshot = await lastCommand(page, 'get_pi_editor');
  const reads = (await commands(page)).filter(command => command.type === 'read_pane').length;
  const lease = { instance: 'a'.repeat(64), pane: target.pane_id, session: target.agent_session_id, pid: 42,
    incarnation: 'b'.repeat(36), token: 'c'.repeat(36), connection: 'synthetic', target_key: 'target', expires_at: Date.now() + 15000 };
  await reply(page, snapshot, { capability: 'pi_editor', draft: '123456', revision: 'd'.repeat(64), lease });
  await expect.poll(async () => (await commands(page)).filter(command => command.type === 'read_pane').length).toBeGreaterThan(reads);
  await replyToPaneRead(page, 'Pi editor');
  const prompt = page.getByRole('combobox', { name: 'Prompt', exact: true });
  await expect(prompt).toHaveValue('123456');
  await prompt.fill('123456abc');
  const send = page.getByRole('button', { name: 'Send prompt', exact: true });
  await expect(send).toBeEnabled();
  await send.click();
  const request = await lastCommand(page, 'send_pi_editor');
  expect(request).toMatchObject({ text: '123456abc', expected_revision: 'd'.repeat(64), pane_id: target.pane_id });
  if (conflict) {
    const snapshots = (await commands(page)).filter(command => command.type === 'get_pi_editor').length;
    await reply(page, request, { draft_conflict: true, not_started: true }, { phase: 'not_started', ok: false, error: 'Computer draft changed' });
    await expect.poll(async () => (await commands(page)).filter(command => command.type === 'get_pi_editor').length).toBeGreaterThan(snapshots);
    await reply(page, await lastCommand(page, 'get_pi_editor'), { capability: 'pi_editor', draft: 'new desktop', revision: 'e'.repeat(64), lease });
    await expect(prompt).toHaveValue('123456abc');
    await expect(page.getByText('The computer draft changed. Choose which draft to use before sending.')).toBeVisible();
    await expect(send).toBeDisabled();
  } else {
    await reply(page, request, {}, { phase: 'completed' });
    await expect(prompt).toHaveValue('');
  }
  expect((await commands(page)).filter(command => ['submit_prompt', 'send_keys', 'send_terminal_text'].includes(String(command.type)))).toEqual([]);
});
