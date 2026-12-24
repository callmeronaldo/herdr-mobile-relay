import { test, expect } from 'bun:test';
import { createConnection } from 'node:net';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createEditorIngress, startBridge } from '../relay/pi-command-bridge/bridge.mjs';

function fixture() {
  let text = 'desktop';
  let focus;
  let blocked = false;
  let session = { id: 'session', file: '/synthetic/session.jsonl' };
  let clock = 1000;
  const submitted = [];
  const editor = {
    getText: () => text,
    setText(value) { text = value; },
    onSubmit(value) { submitted.push(value); },
    handleInput(key) {
      if (key === '\r') {
        const value = text;
        text = '';
        this.onSubmit(value);
      }
    },
  };
  focus = editor;
  const ui = { getEditorText: () => text, setEditorText(value) { editor.setText(value); } };
  const identity = { instance: 'a'.repeat(64), pane: 'pane', session: 'session', pid: 42 };
  const incarnation = 'b'.repeat(36);
  const ingress = createEditorIngress({ identity, sessionFile: session.file, incarnation, currentSession: () => session,
    ui, tui: { getFocusedComponent: () => focus }, blocked: () => blocked, now: () => clock });
  const base = { ...identity, challenge: 'c'.repeat(32), connection: 'connection', target_key: 'target' };
  const snapshot = () => ingress({ ...base, operation: 'editor_snapshot' });
  const request = (state, value = 'desktop mobile') => ({ ...base, operation: 'send_editor', incarnation,
    token: state.token, revision: state.revision, request_id: `${incarnation}_request`, text: value });
  return { editor, ui, ingress, base, snapshot, request, submitted, setText(value) { text = value; },
    text: () => text, setFocus(value) { focus = value; }, setBlocked(value) { blocked = value; },
    setSession(value) { session = value; }, advance() { clock += 20_000; } };
}

test('reads and submits the visible text through the native editor once', () => {
  const f = fixture();
  const state = f.snapshot();
  expect(state).toMatchObject({ status: 'available', capability: 'pi_editor', draft: 'desktop' });
  const request = f.request(state);
  expect(f.ingress(request)).toMatchObject({ status: 'submitted', sent_at: 1000 });
  expect(f.text()).toBe('');
  expect(f.submitted).toEqual(['desktop mobile']);
  expect(f.ingress(request).status).toBe('submitted');
  expect(f.submitted).toHaveLength(1);
});

test('waits for an async native submission before confirming it', async () => {
  const f = fixture();
  const request = f.request(f.snapshot());
  let finish;
  f.editor.onSubmit = value => { f.submitted.push(value); return new Promise(resolve => { finish = resolve; }); };
  const pending = f.ingress(request);
  expect(f.ingress(request).status).toBe('unconfirmed');
  expect(f.submitted).toEqual(['desktop mobile']);
  finish();
  expect((await pending).status).toBe('submitted');
  expect(f.ingress(request).status).toBe('submitted');
  expect(f.submitted).toHaveLength(1);
});

test('confirms an async native submission that clears the editor on completion', async () => {
  const f = fixture();
  const request = f.request(f.snapshot());
  f.editor.onSubmit = value => { f.submitted.push(value); return Promise.resolve(); };
  f.editor.handleInput = function (key) {
    if (key !== '\r') return;
    const value = this.getText();
    this.onSubmit(value).then(() => this.setText(''));
  };
  expect((await f.ingress(request)).status).toBe('submitted');
  expect(f.text()).toBe('');
  expect(f.submitted).toEqual(['desktop mobile']);
});

test('leaves failed async native submissions unconfirmed even after the editor clears', async () => {
  for (const restore of [false, true]) {
    const f = fixture();
    const request = f.request(f.snapshot());
    f.editor.onSubmit = async value => {
      f.submitted.push(value);
      if (restore) f.setText(value);
      throw new Error('synthetic failure');
    };
    expect((await f.ingress(request)).status).toBe('unconfirmed');
    expect(f.text()).toBe(restore ? 'desktop mobile' : '');
    expect(f.ingress(request).status).toBe('unconfirmed');
    expect(f.submitted).toHaveLength(1);
  }
});

test('returns async submission failures as unconfirmed over the private socket', async () => {
  const f = fixture();
  const directory = await mkdtemp(join(tmpdir(), 'pi-editor-'));
  const identity = { instance: f.base.instance, pane: f.base.pane, session: f.base.session, pid: process.pid };
  const sessionFile = '/synthetic/session.jsonl';
  f.editor.onSubmit = async value => { f.submitted.push(value); throw new Error('synthetic failure'); };
  const close = await startBridge({ ...identity, sessionFile, directory, editor: { ui: f.ui,
    tui: { getFocusedComponent: () => f.editor }, currentSession: () => ({ id: identity.session, file: sessionFile }), blocked: () => false } });
  const exchange = request => new Promise((resolve, reject) => {
    const socket = createConnection(join(directory, `${process.pid}.sock`));
    let data = '';
    socket.on('connect', () => socket.end(JSON.stringify(request) + '\n'));
    socket.on('data', chunk => { data += chunk; });
    socket.on('error', reject);
    socket.on('end', () => { try { resolve(JSON.parse(data)); } catch (error) { reject(error); } });
  });
  try {
    const base = { ...f.base, ...identity };
    const state = await exchange({ ...base, operation: 'editor_snapshot' });
    const request = { ...base, operation: 'send_editor', incarnation: state.incarnation, token: state.token,
      revision: state.revision, request_id: `${state.incarnation}_request`, text: 'desktop mobile' };
    expect((await exchange(request)).status).toBe('unconfirmed');
    expect((await exchange(request)).status).toBe('unconfirmed');
    expect(f.submitted).toEqual(['desktop mobile']);
  } finally { await close(); await rm(directory, { recursive: true, force: true }); }
});

test('reads and submits an editor installed after the bridge started', () => {
  const f = fixture();
  const replacement = {
    getText: () => f.text(),
    setText(value) { f.setText(value); },
    onSubmit(value) { f.submitted.push(value); },
    handleInput(key) {
      if (key === '\r') {
        const value = f.text();
        f.setText('');
        this.onSubmit(value);
      }
    },
  };
  f.setFocus(replacement);
  const state = f.snapshot();
  expect(state).toMatchObject({ status: 'available', draft: 'desktop' });
  expect(f.ingress(f.request(state, 'desktop mobile'))).toMatchObject({ status: 'submitted', sent_at: 1000 });
  expect(f.submitted).toEqual(['desktop mobile']);
  expect(f.text()).toBe('');
});

test('refuses desktop edits, different targets and unsafe input without changing either draft', () => {
  const f = fixture();
  const state = f.snapshot();
  const request = f.request(state);
  f.setText('new desktop');
  expect(f.ingress(request).status).toBe('conflict');
  expect(f.text()).toBe('new desktop');
  expect(f.submitted).toHaveLength(0);
  for (const field of ['pane', 'session', 'pid', 'connection', 'target_key', 'incarnation', 'token']) {
    expect(f.ingress({ ...request, [field]: field === 'pid' ? 43 : 'wrong' }).status).toBe('not_started');
  }
  f.setFocus({});
  expect(f.snapshot().status).toBe('not_started');
  f.setFocus(f.editor);
  f.setBlocked(true);
  expect(f.snapshot().status).toBe('not_started');
  f.setBlocked(false);
  f.setSession({ id: 'other', file: '/synthetic/session.jsonl' });
  expect(f.snapshot().status).toBe('not_started');
});

test('does not submit if focus changes during editor replacement', () => {
  const f = fixture();
  const state = f.snapshot();
  f.ui.setEditorText = value => { f.editor.setText(value); f.setFocus({}); };
  expect(f.ingress(f.request(state)).status).toBe('unconfirmed');
  expect(f.text()).toBe('desktop mobile');
  expect(f.submitted).toHaveLength(0);
});

test('does not submit when the editor changes the supplied text', () => {
  const f = fixture();
  const state = f.snapshot();
  f.ui.setEditorText = value => { f.editor.setText(value.replaceAll('\t', '    ')); };
  expect(f.ingress(f.request(state, 'tab\ttext')).status).toBe('unconfirmed');
  expect(f.text()).toBe('tab    text');
  expect(f.submitted).toHaveLength(0);
});

test('keeps an uncertain handoff fenced and rejects expired or malformed requests', () => {
  const f = fixture();
  const state = f.snapshot();
  f.editor.handleInput = () => {};
  const request = f.request(state);
  expect(f.ingress(request).status).toBe('unconfirmed');
  expect(f.text()).toBe('desktop mobile');
  expect(f.ingress(request).status).toBe('unconfirmed');
  expect(f.ingress({ ...request, text: 'different' }).status).toBe('not_started');
  const expired = fixture();
  const old = expired.snapshot();
  expired.advance();
  expect(expired.ingress(expired.request(old)).status).toBe('not_started');
  for (const text of ['', '\x1b[A', '\ud800', 'x'.repeat(100_001)]) {
    const next = fixture();
    expect(next.ingress(next.request(next.snapshot(), text)).status).toBe('not_started');
  }
});
