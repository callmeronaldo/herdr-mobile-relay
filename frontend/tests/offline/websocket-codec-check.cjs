// Executes the production WebSocket channel with a fake browser socket and
// verifies the negotiated subprotocol selects the matching E2EE frame codec.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const ts = (() => { try { return require('typescript'); } catch { return require(path.join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'typescript')); } })();
const repo = path.resolve(__dirname, '../../..');
const lib = path.join(repo, 'frontend/src/lib');
const E2EE_SUBPROTOCOL = 'herdr-e2ee-v2';
const E2EE_BINARY_SUBPROTOCOL = 'herdr-e2ee-v2-binary';
class FakeWebSocket {
  static OPEN = 1;
  static selectedProtocol = E2EE_BINARY_SUBPROTOCOL;
  static instances = [];
  constructor(url, protocols) {
    this.url = url; this.protocols = protocols; this.protocol = FakeWebSocket.selectedProtocol;
    this.readyState = FakeWebSocket.OPEN; this.sent = []; this.binaryType = 'blob';
    FakeWebSocket.instances.push(this);
  }
  send(frame) { this.sent.push(frame); }
  close() { this.readyState = 3; }
}
global.WebSocket = FakeWebSocket;
let capturedChannel;
const stubs = {
  '../e2ee': { E2EE_SUBPROTOCOL, E2EE_BINARY_SUBPROTOCOL },
  './encrypted': {
    createEncryptedTransport(options) {
      return {
        connect() {
          capturedChannel = options.createChannel({
            onOpen() {}, onFrame(frame) { capturedChannel.lastFrame = frame; }, onClose(detail) { capturedChannel.closeDetail = detail; },
          }, true);
          capturedChannel.open();
          FakeWebSocket.instances.at(-1).onopen?.();
        },
        send() { return false; }, close() { capturedChannel.close(); },
      };
    },
  },
};
function load(id) {
  const file = path.join(lib, `${id}.ts`);
  const compiled = ts.transpileModule(fs.readFileSync(file, 'utf8'), {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS }, fileName: file, reportDiagnostics: true,
  });
  assert.equal(compiled.diagnostics.filter(d => d.category === ts.DiagnosticCategory.Error).length, 0, file);
  const module = { exports: {} };
  new Function('require', 'module', 'exports', compiled.outputText)(specifier => {
    if (stubs[specifier]) return stubs[specifier];
    throw new Error(`unexpected import ${specifier}`);
  }, module, module.exports);
  return module.exports;
}
const { createWebSocketTransport } = load('transports/websocket');
const handlers = { onMessage() {}, onStatus() {} };
const relay = { id: 'r', label: 'Relay', url: 'wss://relay.example/ws', token: 'token' };

FakeWebSocket.selectedProtocol = E2EE_BINARY_SUBPROTOCOL;
let transport = createWebSocketTransport(relay, handlers, {});
transport.connect();
let socket = FakeWebSocket.instances.at(-1);
assert.deepEqual(socket.protocols, [E2EE_BINARY_SUBPROTOCOL, E2EE_SUBPROTOCOL]);
assert.equal(socket.binaryType, 'arraybuffer');
assert.equal(capturedChannel.codec, 'binary');
const incoming = Uint8Array.from([2, 0, 0, 0, 0, 0, 0, 0, 0, 1]).buffer;
socket.onmessage({ data: incoming });
assert(capturedChannel.lastFrame instanceof Uint8Array);
assert.deepEqual(Array.from(capturedChannel.lastFrame), Array.from(new Uint8Array(incoming)));
const outgoing = Uint8Array.from([2, 0, 1]);
capturedChannel.sendFrame(outgoing);
assert.equal(socket.sent[0], outgoing);
transport.close();

FakeWebSocket.selectedProtocol = E2EE_SUBPROTOCOL;
transport = createWebSocketTransport(relay, handlers, {});
transport.connect();
socket = FakeWebSocket.instances.at(-1);
assert.equal(capturedChannel.codec, 'json');
socket.onmessage({ data: '{"type":"e2ee_server_hello"}' });
assert.equal(capturedChannel.lastFrame, '{"type":"e2ee_server_hello"}');
transport.close();
console.log('PASS WebSocket prefers Binary E2EE and falls back to legacy JSON subprotocol');
