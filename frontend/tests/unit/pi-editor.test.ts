import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import PromptComposer from '$components/PromptComposer.svelte';
import ManageDialog from '$components/ManageDialog.svelte';
import { relayStore } from '$lib/store';
import { securityState } from '$lib/security';
import { loadPromptDraft, savePromptDraft } from '$lib/prompt-drafts';
import type { Agent, TerminalFrame } from '$lib/types';
import { MockWebSocket } from '../support/relay';

let agent: Agent;
let socket: MockWebSocket;
let now = 1000;
let generation = 500;
let draft = '123456';
let revision = 'd'.repeat(64);
let phase = 'completed';
let holdSnapshot = false;
let releaseSnapshot: (() => void) | undefined;
let holdSend = false;
let releaseSend: (() => void) | undefined;

class EditorSocket extends MockWebSocket {
  send(value: string) {
    super.send(value);
    const command = JSON.parse(value);
    if (command.type === 'get_pi_editor') {
      const capturedDraft = draft;
      const capturedRevision = revision;
      const respond = () => {
        now++;
        this.message({ type: 'command_result', request_id: command.request_id, ok: true, phase: 'completed', data: {
          capability: 'pi_editor', draft: capturedDraft, revision: capturedRevision, lease: { instance: 'a'.repeat(64), pane: 'pane', session: agent.agent_session_id,
            pid: 42, incarnation: 'b'.repeat(36), token: 'c'.repeat(36), connection: 'connection', target_key: 'exact-target', expires_at: Date.now() + 15000 },
        } });
      };
      if (holdSnapshot) releaseSnapshot = respond;
      else queueMicrotask(respond);
    }
    if (command.type === 'read_pane') queueMicrotask(() => {
      now++;
      this.message({ type: 'pane_content', pane_id: 'pane', request_id: command.request_id, target: command.target, content: 'Pi editor', content_fingerprint: 'editor-frame', no_echo: false });
    });
    if (command.type === 'send_pi_editor') {
      const respond = () => {
        if (command.expected_revision !== revision) {
          this.message({ type: 'command_result', request_id: command.request_id, ok: false, phase: 'not_started', error: 'Computer draft changed', data: { draft_conflict: true } });
        } else {
          if (phase === 'completed') { draft = ''; revision = 'e'.repeat(64); }
          this.message({ type: 'command_result', request_id: command.request_id, ok: true, phase, data: phase === 'unconfirmed' ? { sent_at: 5000 } : {} });
        }
      };
      if (holdSend) releaseSend = respond;
      else queueMicrotask(respond);
    }
  }
}
const commands = (type: string) => socket.messages().filter(command => command.type === type);
const input = () => screen.getByLabelText('Prompt');
async function frame(view: { rerender: (props: { frame?: TerminalFrame }) => Promise<void> }) {
  await vi.advanceTimersByTimeAsync(0);
  await view.rerender({ frame: get(relayStore.terminalFrames).get(agent.pane_id) });
  await vi.advanceTimersByTimeAsync(0);
  await view.rerender({ frame: get(relayStore.terminalFrames).get(agent.pane_id) });
  await tick();
}
async function mount() {
  const view = render(PromptComposer, { agent });
  relayStore.readPane(agent, false, 30);
  await frame(view);
  return view;
}
async function submit() { await fireEvent.submit(screen.getByRole('form', { name: 'Send a prompt' })); await vi.advanceTimersByTimeAsync(0); }

beforeEach(() => {
  vi.useFakeTimers();
  now += 10000; draft = '123456'; revision = 'd'.repeat(64); phase = 'completed'; holdSnapshot = false; releaseSnapshot = undefined; holdSend = false; releaseSend = undefined;
  vi.spyOn(performance, 'now').mockImplementation(() => now);
  localStorage.clear(); sessionStorage.clear();
  MockWebSocket.instances = [];
  vi.stubGlobal('WebSocket', EditorSocket);
  relayStore.destroy(); relayStore.setHidden(false); relayStore.relayConfigs.set([]);
  securityState.set({ locked: false, busy: false, reason: 'open', status: '', hint: '' });
  vi.spyOn(relayStore, 'deviceCredential').mockReturnValue({ role: 'controller' } as never);
  vi.spyOn(relayStore, 'showToast');
  relayStore.addRelay({ id: 'pi-editor', label: 'Synthetic', url: 'ws://127.0.0.1:8871', token: '' });
  socket = MockWebSocket.instances.at(-1)!; socket.open();
  socket.message({ type: 'push_config', protocol: 3, capabilities: ['pi_editor', 'secret_input'], inventory: { state: 'ready' } });
  const relay = get(relayStore.relayConfigs)[0];
  agent = { relay_id: relay.id, relay_label: relay.label, pane_id: `${relay.id}::pane`, raw_pane_id: 'pane', server_session_id: 'primary', terminal_id: 'terminal',
    generation: ++generation, agent_session_id: `session-${generation}`, agent: 'pi', status: 'idle' };
  socket.message({ type: 'agents', agents: [{ ...agent, pane_id: 'pane' }] });
});
afterEach(() => { cleanup(); relayStore.destroy(); relayStore.setHidden(false); vi.useRealTimers(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it('keeps the editor ready across live pane deltas after a fresh read', async () => {
  const view = await mount();
  relayStore.watchPane(agent, 30);
  const read = commands('read_pane').at(-1)!;
  now += 100;
  socket.message({ type: 'pane_delta', pane_id: 'pane', target: read.target, format: 'ansi', base_fingerprint: 'editor-frame', content_fingerprint: 'editor-frame-2', no_echo: false, segments: [{ text: 'Pi editor' }] });
  await frame(view);
  expect(get(relayStore.terminalFrames).get(agent.pane_id)?.readStartedAt).toBeUndefined();
  expect(screen.getByRole('button', { name: 'Send prompt' })).toBeEnabled();
  await fireEvent.input(input(), { target: { value: '123456abc' } });
  await submit();
  expect(commands('send_pi_editor')).toHaveLength(1);
  expect(commands('send_pi_editor')[0]).toMatchObject({ text: '123456abc' });
});

it('loads the computer draft and submits exactly the edited text once', async () => {
  await mount();
  expect(input()).toHaveValue('123456');
  await fireEvent.input(input(), { target: { value: '123456abc' } });
  await submit();
  expect(commands('send_pi_editor')).toHaveLength(1);
  expect(commands('send_pi_editor')[0]).toMatchObject({ text: '123456abc', expected_revision: 'd'.repeat(64) });
  expect(commands('submit_prompt')).toHaveLength(0);
  expect(input()).toHaveValue('');
});

it('preserves Pi working guidance and submits native slash commands through the editor', async () => {
  agent = { ...agent, status: 'working' };
  socket.message({ type: 'agents', agents: [{ ...agent, pane_id: 'pane' }] });
  await mount();
  expect(input()).toHaveAttribute('placeholder', 'Adds to task');
  expect(input()).toHaveAccessibleDescription('Pi is working. Send adds this to its current task.');
  await fireEvent.input(input(), { target: { value: '/name synthetic' } });
  expect(input()).toHaveAttribute('placeholder', 'Type a reply…');
  await submit();
  expect(commands('send_pi_editor')[0]).toMatchObject({ text: '/name synthetic' });
  expect(commands('submit_prompt')).toHaveLength(0);
});

it('does not read or send the Pi editor for a reader device', async () => {
  vi.mocked(relayStore.deviceCredential).mockReturnValue({ role: 'reader' } as never);
  await mount();
  await fireEvent.input(input(), { target: { value: 'reader input' } });
  await submit();
  expect(commands('get_pi_editor')).toHaveLength(0);
  expect(commands('send_pi_editor')).toHaveLength(0);
  expect(commands('submit_prompt')).toHaveLength(0);
});

it('ignores an earlier snapshot arriving after a successful submission', async () => {
  const view = await mount();
  holdSnapshot = true;
  now += 2000;
  await vi.advanceTimersByTimeAsync(2000);
  const stale = releaseSnapshot;
  expect(stale).toBeDefined();
  await fireEvent.input(input(), { target: { value: '123456abc' } });
  await submit();
  expect(input()).toHaveValue('');
  holdSnapshot = false;
  stale!();
  await frame(view);
  expect(input()).toHaveValue('');
  expect(commands('send_pi_editor')).toHaveLength(1);
});

it.each(['none', 'different', 'same'])('handles a view change while sending and preserves %s new edits', async edit => {
  holdSend = true;
  const view = await mount();
  await fireEvent.input(input(), { target: { value: '123456abc' } });
  await submit();
  expect(releaseSend).toBeDefined();
  view.unmount();
  const next = await mount();
  expect(input()).toHaveValue('123456abc');
  if (edit !== 'none') {
    await fireEvent.input(input(), { target: { value: 'new phone edit' } });
    if (edit === 'same') await fireEvent.input(input(), { target: { value: '123456abc' } });
  }
  releaseSend!();
  await frame(next);
  expect(input()).toHaveValue(edit === 'none' ? '' : edit === 'same' ? '123456abc' : 'new phone edit');
  expect(commands('send_pi_editor')).toHaveLength(1);
});

it('does not treat a new phone edit during an in-flight send as a computer conflict', async () => {
  holdSend = true;
  const view = await mount();
  await fireEvent.input(input(), { target: { value: '123456abc' } });
  await submit();
  expect(releaseSend).toBeDefined();
  view.unmount();
  const next = await mount();
  await fireEvent.input(input(), { target: { value: 'next phone edit' } });
  releaseSend!();
  await vi.advanceTimersByTimeAsync(0);
  await frame(next);
  await vi.advanceTimersByTimeAsync(2_000);
  await frame(next);
  expect(input()).toHaveValue('next phone edit');
  expect(screen.queryByText('The computer draft changed. Choose which draft to use before sending.')).not.toBeInTheDocument();
});

it('refreshes an unchanged phone draft when the computer edits or sends', async () => {
  const view = await mount();
  draft = 'desktop edit'; revision = 'e'.repeat(64); now += 2000;
  await vi.advanceTimersByTimeAsync(2000); await frame(view);
  expect(input()).toHaveValue('desktop edit');
  draft = ''; revision = 'f'.repeat(64); now += 2000;
  await vi.advanceTimersByTimeAsync(2000); await frame(view);
  expect(input()).toHaveValue('');
  expect(commands('send_pi_editor')).toHaveLength(0);
});

it('does not restore a mirrored draft after it was sent on the computer', async () => {
  const view = await mount();
  expect(input()).toHaveValue('123456');
  expect(loadPromptDraft(agent)).toBe('');
  view.unmount();
  draft = ''; revision = 'e'.repeat(64);
  await mount();
  expect(input()).toHaveValue('');
});

it('retains a phone edit across views when the computer draft has not changed', async () => {
  const view = await mount();
  await fireEvent.input(input(), { target: { value: 'phone edit' } });
  expect(loadPromptDraft(agent)).toBe('phone edit');
  view.unmount();
  await mount();
  expect(input()).toHaveValue('phone edit');
  expect(screen.queryByText('The computer draft changed. Choose which draft to use before sending.')).not.toBeInTheDocument();
});

it.each(['typing', 'clear button'])('retains an intentionally empty phone draft across views using %s', async method => {
  const view = await mount();
  if (method === 'typing') await fireEvent.input(input(), { target: { value: '' } });
  else await fireEvent.click(screen.getByRole('button', { name: 'Clear prompt text' }));
  view.unmount();
  const reopened = await mount();
  expect(input()).toHaveValue('');
  expect(screen.queryByText('The computer draft changed. Choose which draft to use before sending.')).not.toBeInTheDocument();
  draft = 'new desktop'; revision = 'e'.repeat(64); now += 2000;
  await vi.advanceTimersByTimeAsync(2000); await frame(reopened);
  expect(input()).toHaveValue('');
  expect(screen.getByText('The computer draft changed. Choose which draft to use before sending.')).toBeVisible();
});

it('retains a phone edit and detects a computer send across views', async () => {
  const view = await mount();
  await fireEvent.input(input(), { target: { value: 'phone edit' } });
  view.unmount();
  draft = ''; revision = 'e'.repeat(64);
  const reopened = await mount();
  expect(input()).toHaveValue('phone edit');
  expect(screen.getByText('The computer draft changed. Choose which draft to use before sending.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Send prompt' })).toBeDisabled();
  reopened.unmount();
  await mount();
  expect(input()).toHaveValue('phone edit');
  expect(screen.getByText('The computer draft changed. Choose which draft to use before sending.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Send prompt' })).toBeDisabled();
});

it('keeps both drafts and requires a choice when the computer changes', async () => {
  const view = await mount();
  await fireEvent.input(input(), { target: { value: 'phone edit' } });
  draft = 'new desktop'; revision = 'e'.repeat(64); now += 2000;
  await vi.advanceTimersByTimeAsync(2000); await frame(view);
  expect(input()).toHaveValue('phone edit');
  expect(screen.getByText('new desktop')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Send prompt' })).toBeDisabled();
  await fireEvent.click(screen.getByRole('button', { name: 'Use computer draft' }));
  expect(input()).toHaveValue('new desktop');
  expect(commands('send_pi_editor')).toHaveLength(0);
});

it('does not replace an intentional empty edit while the first computer draft is loading', async () => {
  holdSnapshot = true;
  const view = await mount();
  await fireEvent.input(input(), { target: { value: 'temporary text' } });
  await fireEvent.input(input(), { target: { value: '' } });
  expect(releaseSnapshot).toBeDefined();
  releaseSnapshot!();
  await frame(view);
  expect(input()).toHaveValue('');
  expect(screen.getByText('123456')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Send prompt' })).toBeDisabled();
});

it('does not silently resolve an existing phone/computer draft conflict on refresh', async () => {
  savePromptDraft(agent, 'phone draft');
  const view = await mount();
  expect(input()).toHaveValue('phone draft');
  expect(screen.getByText('123456')).toBeInTheDocument();
  now += 2000;
  await vi.advanceTimersByTimeAsync(2000); await frame(view);
  expect(screen.getByRole('button', { name: 'Send prompt' })).toBeDisabled();
  await fireEvent.click(screen.getByRole('button', { name: 'Keep phone draft and replace computer draft' }));
  await submit();
  expect(commands('send_pi_editor')[0]).toMatchObject({ text: 'phone draft', expected_revision: 'd'.repeat(64) });
});

it('preserves the phone draft when the computer changes between refresh and send', async () => {
  const view = await mount();
  await fireEvent.input(input(), { target: { value: 'phone edit' } });
  draft = 'new desktop'; revision = 'e'.repeat(64);
  await submit();
  expect(input()).toHaveValue('phone edit');
  expect(commands('send_pi_editor')).toHaveLength(1);
  expect(commands('submit_prompt')).toHaveLength(0);
  expect(screen.getByRole('button', { name: 'Send prompt' })).toBeDisabled();
  await vi.advanceTimersByTimeAsync(0);
  await frame(view);
  expect(screen.getByText('new desktop')).toBeInTheDocument();
  await fireEvent.click(screen.getByRole('button', { name: 'Keep phone draft and replace computer draft' }));
  await submit();
  expect(commands('send_pi_editor')).toHaveLength(2);
  expect(commands('send_pi_editor')[1]).toMatchObject({ text: 'phone edit', expected_revision: 'e'.repeat(64) });
});

it.each([false, true])('renames Pi only when the computer editor is empty (has draft: %s)', async hasDraft => {
  draft = hasDraft ? 'desktop draft' : '';
  render(ManageDialog, { agent, open: true });
  await fireEvent.click(screen.getByRole('button', { name: 'Rename Session' }));
  await fireEvent.input(screen.getByLabelText('New session name'), { target: { value: 'test-name' } });
  await fireEvent.click(screen.getByRole('button', { name: /^Rename$/ }));
  await vi.advanceTimersByTimeAsync(0);
  if (hasDraft) {
    expect(relayStore.showToast).toHaveBeenCalledWith('The computer has an unsent Pi draft. Finish it before renaming.', true);
    expect(commands('send_pi_editor')).toHaveLength(0);
  } else {
    expect(commands('send_pi_editor')).toHaveLength(1);
    expect(commands('send_pi_editor')[0]).toMatchObject({ text: '/rename test-name', expected_revision: 'd'.repeat(64) });
    expect(relayStore.showToast).toHaveBeenCalledWith('Session rename sent for test-name.');
  }
  expect(commands('submit_prompt')).toHaveLength(0);
});

it('retains the phone text and fences an unconfirmed handoff across view changes', async () => {
  const view = await mount(); phase = 'unconfirmed';
  await fireEvent.input(input(), { target: { value: '123456abc' } });
  await submit();
  expect(input()).toHaveValue('123456abc');
  expect(screen.getByText('Sent to Pi — not confirmed')).toBeVisible();
  view.unmount();
  await mount();
  expect(input()).toHaveValue('123456abc');
  expect(screen.getByText('Sent to Pi — not confirmed')).toBeVisible();
  await submit();
  expect(commands('send_pi_editor')).toHaveLength(1);
  expect(commands('submit_prompt')).toHaveLength(0);
});

it('rejects invalid Pi editor text without touching the computer draft', async () => {
  await mount();
  await fireEvent.input(input(), { target: { value: ' \t' } });
  await submit();
  expect(input()).toHaveValue(' \t');
  expect(commands('send_pi_editor')).toHaveLength(0);
  expect(relayStore.showToast).toHaveBeenCalledWith('Pi prompts must contain text, be at most 100,000 characters, and have no unsupported control characters.', true);
});

it('never dispatches normal Pi input to a hidden terminal prompt', async () => {
  const view = await mount();
  const current = get(relayStore.terminalFrames).get(agent.pane_id)!;
  await view.rerender({ frame: { ...current, noEcho: true } });
  await fireEvent.input(input(), { target: { value: 'private value' } });
  await submit();
  expect(commands('send_pi_editor')).toHaveLength(0);
  expect(commands('submit_prompt')).toHaveLength(0);
  expect(JSON.stringify(localStorage)).not.toContain('private value');
});

it('does not show the editor notice while the first snapshot loads or a send is pending', async () => {
  holdSnapshot = true;
  const view = await mount();
  expect(releaseSnapshot).toBeDefined();
  expect(screen.queryByText('Pi sending needs a focused editor and current Pi Integration. Check the computer or reload Pi.')).not.toBeInTheDocument();
  releaseSnapshot!();
  await frame(view);
  holdSend = true;
  await fireEvent.input(input(), { target: { value: '123456abc' } });
  await submit();
  expect(releaseSend).toBeDefined();
  expect(screen.queryByText('Pi sending needs a focused editor and current Pi Integration. Check the computer or reload Pi.')).not.toBeInTheDocument();
  releaseSend!();
  await frame(view);
  expect(screen.queryByText('Pi sending needs a focused editor and current Pi Integration. Check the computer or reload Pi.')).not.toBeInTheDocument();
});

it('stops editor polling and hides its notice during a hidden terminal prompt', async () => {
  const view = await mount();
  const current = get(relayStore.terminalFrames).get(agent.pane_id)!;
  const probes = commands('get_pi_editor').length;
  await view.rerender({ frame: { ...current, noEcho: true, noEchoPrompt: 'Password:' } });
  await vi.advanceTimersByTimeAsync(2_000);
  expect(commands('get_pi_editor')).toHaveLength(probes);
  expect(screen.queryByText('Pi sending needs a focused editor and current Pi Integration. Check the computer or reload Pi.')).not.toBeInTheDocument();
});
