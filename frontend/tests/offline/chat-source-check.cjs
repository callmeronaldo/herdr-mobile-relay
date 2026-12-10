// Offline source tests; use the project TypeScript, or the globally installed one.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const ts = (() => { try { return require('typescript'); } catch { return require(path.join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'typescript')); } })();
const root = path.resolve(__dirname, '../../src/lib');
const modules = new Map();
const entry = ['chat-sessions', 'chat-tools', 'chat-markdown', 'markdown', 'code-reading', 'syntax-colours'];
function collect(id) {
  if (modules.has(id)) return;
  const file = path.join(root, `${id}.ts`);
  const result = ts.transpileModule(fs.readFileSync(file, 'utf8'), { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS }, fileName: file, reportDiagnostics: true });
  assert.equal(result.diagnostics.filter(d => d.category === ts.DiagnosticCategory.Error).length, 0, file);
  const output = result.outputText.replace(/require\("(\.[^"]+)"\)/g, (_, specifier) => `require(${JSON.stringify(path.posix.normalize(path.posix.join(path.posix.dirname(id), specifier)))})`);
  modules.set(id, output);
  for (const match of output.matchAll(/require\("([^"]+)"\)/g)) collect(match[1]);
}
entry.forEach(collect);
const cache = {};
function load(id) {
  if (cache[id]) return cache[id].exports;
  const module = { exports: {} }; cache[id] = module;
  new Function('require', 'module', 'exports', modules.get(id))(load, module, module.exports);
  return module.exports;
}
const { chatSessionGroups, chatSessionStatus, needsChatAttention } = load('chat-sessions');
const { chatToolGroups } = load('chat-tools');
const { commonMarkdownPrefix } = load('chat-markdown');
const { safeMarkdownHtml } = load('markdown');
const { scanCode } = load('syntax-colours');
const { fenceLanguage, fileLanguage } = load('code-reading');
const agent = (relay, fields = {}) => ({ relay_id: relay, relay_label: relay, raw_pane_id: 'p1', pane_id: `${relay}:p1`, workspace_id: 'w1', cwd: '/code/proj', project: 'Project', agent: 'pi', status: 'working', ...fields });
const a = agent('A', { status: 'blocked', attention_kind: 'question' });
const b = agent('B');
const c = new Map([['A', { status:'connected', inventory:{state:'ready'} }], ['B', {status:'connected', inventory:{state:'ready'}}]]);
let count = 0;
function test(name, fn) { fn(); count++; console.log(`PASS ${name}`); }
test('workspace identity is scoped by relay', () => { const groups = chatSessionGroups([a,b], [], c, '', false); assert.equal(groups.length, 2); assert.notEqual(groups[0].key, groups[1].key); });
test('pending filter respects backend attention semantics', () => { assert.equal(chatSessionGroups([a,b], [], c, '', true).flatMap(g=>g.agents)[0], a); assert.equal(needsChatAttention({...a, attention_kind:'chat'},c), false); });
test('offline and unavailable inventory do not present stale pending actions', () => {const disconnected = new Map([['A',{status:'disconnected'}]]); assert.equal(needsChatAttention(a,disconnected),false); assert.equal(chatSessionStatus(a,disconnected).label,'Offline'); assert.equal(chatSessionStatus(a,new Map([['A',{status:'connected',inventory:{state:'starting'}}]])).label,'Inventory unavailable');});
test('case-insensitive workspace search and empty result', () => {assert.equal(chatSessionGroups([a,b], [],c,'PROJECT',false).length,2); assert.equal(chatSessionGroups([a,b], [],c,'none',false).length,0);});
test('ordinary tools collapse without hiding decision boundaries or changing order', () => { const tools = ['Read','Bash','AskUserQuestion','Edit','AskUserQuestion'].map(name=>({name})); const groups=chatToolGroups(tools); assert.deepEqual(groups.map(g=>[g.question,g.items.map(i=>i.index)]),[[false,[0,1]],[true,[2]],[false,[3]],[true,[4]]]); assert.deepEqual(groups.flatMap(g=>g.items.map(i=>i.tool)),tools); });
test('incremental block prefix', () => {assert.equal(commonMarkdownPrefix(['a','b'], ['a','b','c']),2); assert.equal(commonMarkdownPrefix(['a','b'], ['a','B']),1); assert.equal(commonMarkdownPrefix(['a'], []),0);});
test('markdown escapes script and unsafe link', () => {const html=safeMarkdownHtml('<script>alert(1)</script>\n\n[bad](javascript:alert(1))'); assert.ok(html.includes('&lt;script&gt;')); assert.ok(!html.includes('<script>')); assert.ok(!html.includes('href="javascript:'));});
test('markdown preserves code indentation and table structure', () => { const html=safeMarkdownHtml('# Heading\n\n```cpp\n  int x = 1;\n```\n\n| A | B |\n| --- | --- |\n| one | two |'); assert.match(html,/<h3>Heading<\/h3>/); assert.match(html,/language-cpp"> {2}int x = 1;/); assert.match(html,/<table>/);});
test('basic markdown emphasis and identifiers', () => {const html=safeMarkdownHtml('*italic* _emphasis_ ~~obsolete~~ ***both*** file_name_test a * b'); assert.match(html,/<em>italic<\/em>/); assert.match(html,/<em>emphasis<\/em>/); assert.match(html,/<del>obsolete<\/del>/); assert.match(html,/<strong><em>both<\/em><\/strong>/); assert.ok(html.includes('file_name_test a * b'));});
test('C++ lexer recognizes tokens without altering source', () => {const text='constexpr int n = 42; // comment\nstd::string s = "abc";'; const tokens=scanCode(text,'cpp'); assert.equal(tokens.map(t=>t.text).join(''),text); assert.ok(tokens.some(t=>t.text==='constexpr' && t.kind==='keyword')); assert.ok(tokens.some(t=>t.text==='// comment' && t.kind==='comment')); assert.equal(fenceLanguage('C++'),'cpp'); assert.equal(fileLanguage('foo.hpp'),'cpp');});
console.log(`${count} source tests passed; ${modules.size} TypeScript modules transpiled.`);
if (process.argv[2]) {
  const definitions = [...modules].map(([id, code]) => `${JSON.stringify(id)}:function(require,module,exports){\n${code}\n}`).join(',\n');
  fs.writeFileSync(process.argv[2], `window.ChatSource=(()=>{const modules={${definitions}};const cache={};function load(id){if(cache[id])return cache[id].exports;const module={exports:{}};cache[id]=module;modules[id](load,module,module.exports);return module.exports;}return Object.fromEntries(${JSON.stringify(entry)}.map(id=>[id,load(id)]));})();`);
}
