// Executes the production PaneStreams class with minimal Svelte/store and relay stubs.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const ts = (() => { try { return require('typescript'); } catch { return require(path.join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'typescript')); } })();
const repo = path.resolve(__dirname, '../../..');
const lib = path.join(repo, 'frontend/src/lib');
let requestId = 0;
const stores = {
  'svelte/store': {
    writable(initial) {
      let value = initial; const subscribers = new Set();
      return {
        set(next) { value = next; for (const subscriber of subscribers) subscriber(value); },
        update(fn) { this.set(fn(value)); },
        subscribe(fn) { subscribers.add(fn); fn(value); return () => subscribers.delete(fn); },
      };
    },
    get(store) { let value; const unsubscribe = store.subscribe(next => { value = next; }); unsubscribe(); return value; },
  },
  './agents': { clientPaneId: (relay, pane) => `${relay}::${pane}` },
  './protocol': { commandRequestId: () => `request-${++requestId}` },
  './preferences': {
    terminalHistoryLines: { subscribe(fn) { fn(1000); return () => {}; } },
    terminalRefreshInterval: { subscribe(fn) { fn(250); return () => {}; } },
  },
  './resource-id': {
    targetRefForAgent: agent => ({ relay_id: agent.relay_id, server_session_id: agent.server_session_id, pane_id: agent.raw_pane_id, terminal_id: agent.terminal_id, generation: agent.generation, agent_session_id: agent.agent_session_id }),
    agentTargetPayload: agent => {
      const target = { relay_id: agent.relay_id, server_session_id: agent.server_session_id, pane_id: agent.raw_pane_id, terminal_id: agent.terminal_id, generation: agent.generation, agent_session_id: agent.agent_session_id };
      return { server_session_id: target.server_session_id, target };
    },
    normalizeFrontendTargetRef(target) { return target; },
    targetRefMatchesAgent(target, agent) { return target.pane_id === agent.raw_pane_id && target.generation === agent.generation && target.terminal_id === agent.terminal_id; },
    targetStoreKey(target) { return `${target.relay_id}:${target.server_session_id}:${target.pane_id}:${target.terminal_id}:${target.generation}:${target.agent_session_id}`; },
  },
};
const cache = new Map();
function load(id) {
  if (cache.has(id)) return cache.get(id).exports;
  const file = path.join(lib, `${id}.ts`);
  const compiled = ts.transpileModule(fs.readFileSync(file, 'utf8'), {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS }, fileName: file, reportDiagnostics: true,
  });
  assert.equal(compiled.diagnostics.filter(d => d.category === ts.DiagnosticCategory.Error).length, 0, file);
  const module = { exports: {} }; cache.set(id, module);
  new Function('require', 'module', 'exports', compiled.outputText)(specifier => {
    if (stores[specifier]) return stores[specifier];
    throw new Error(`unexpected import ${specifier} from ${id}`);
  }, module, module.exports);
  return module.exports;
}
const { PaneStreams } = load('pane-streams');
const agent = { relay_id: 'r', relay_label: 'Relay', raw_pane_id: 'p', pane_id: 'r::p', server_session_id: 'primary', terminal_id: 't', generation: 7, agent_session_id: 's', agent: 'pi' };
const target = stores['./resource-id'].targetRefForAgent(agent);
const sent = [];
const connection = { capabilities: ['pane_realtime_delta'], path: 'websocket' };
const owner = {
  connection: () => connection,
  agents: () => [agent],
  sendRaw: (_relay, message) => { sent.push(message); return true; },
  applyInteraction: () => {},
};
const panes = new PaneStreams(owner);
panes.readPane(agent, true, 30);
const first = sent.at(-1);
assert.equal(first.type, 'read_pane');
assert.equal(first.lines, 30);
assert.equal(first.content_fingerprint, '');
assert.equal(panes.watchPane(agent, 30), true);
assert.equal(sent.some(message => message.type === 'watch_pane'), false);
panes.handleContent('r', {
  type: 'pane_content', request_id: first.request_id, pane_id: 'p', target,
  content: 'Password:', content_fingerprint: 'fp-30', format: 'ansi', no_echo: true, no_echo_prompt: 'Password:',
});
assert.deepEqual(sent.at(-1), {
  type: 'watch_pane', pane_id: 'p', lines: 30, interval_ms: 250, format: 'ansi', content_fingerprint: 'fp-30',
  server_session_id: 'primary', target,
});
panes.readPane(agent, false, 30);
assert.equal(sent.at(-1).content_fingerprint, 'fp-30');
panes.readPane(agent, true, 100);
assert.equal(sent.at(-1).content_fingerprint, '');
panes.unwatchPane(agent);

let clock = 10;
const oldNow = performance.now;
performance.now = () => clock;
panes.readPane(agent, true, 30);
const second = sent.at(-1);
panes.handleContent('r', {
  type: 'pane_content', request_id: second.request_id, pane_id: 'p', target,
  content: 'Password:', content_fingerprint: 'fp-30', format: 'ansi', no_echo: true, no_echo_prompt: 'Password:',
});
clock = 20;
panes.readPane(agent, false, 30);
const unchanged = sent.at(-1);
assert.equal(unchanged.content_fingerprint, 'fp-30');
clock = 30;
panes.handleUnchanged('r', {
  type: 'pane_unchanged', request_id: unchanged.request_id, pane_id: 'p', target,
  content_fingerprint: 'fp-30', format: 'ansi', no_echo: true, no_echo_prompt: 'Password:', attention_kind: 'none',
});
assert.deepEqual(panes.currentFrame(agent.pane_id), {
  paneId: agent.pane_id, content: 'Password:', readStartedAt: 20, receivedAt: 30,
  inputTarget: target, target, noEcho: true, noEchoPrompt: 'Password:', format: 'ansi',
  truncated: undefined, viewportOnly: undefined, viewportRows: undefined, resizeSettling: false,
});
performance.now = oldNow;
console.log('PASS line-budget scoped fingerprints, matching realtime watch, and unchanged observation refresh');
