// Cross-language source-level regression. No Bun, Svelte or network needed.
// Exercises the real Pi event projector, Go suffix helper and client parser/reducer.
// Does not run the full Go handler, WebSocket or production Svelte application.
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { pathToFileURL } = require('node:url');
const ts = (() => { try { return require('typescript'); } catch { return require(path.join(execFileSync('npm', ['root', '-g'], { encoding:'utf8' }).trim(),'typescript')); } })();
const repo = path.resolve(__dirname,'../../..');
const lib = path.join(repo,'frontend/src/lib');
const cache = new Map();
function load(id) {
  // The protocol module imports bytesToHex only for the unrelated fallback UUID path.
  // Use a throwing stub to ensure this offline test cannot exercise it accidentally.
  if (id === '@noble/hashes/utils.js') return { bytesToHex: () => { throw Error('external UUID fallback not covered'); } };
  if (cache.has(id)) return cache.get(id).exports;
  const file = path.join(lib, `${id}.ts`);
  const result = ts.transpileModule(fs.readFileSync(file,'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.CommonJS},fileName:file,reportDiagnostics:true});
  assert.equal(result.diagnostics.filter(d=>d.category===ts.DiagnosticCategory.Error).length,0,file);
  const module = {exports:{}}; cache.set(id,module);
  new Function('require','module','exports',result.outputText)(specifier=>load(specifier.startsWith('.')?path.posix.normalize(path.posix.join(path.posix.dirname(id),specifier)):specifier),module,module.exports);
  return module.exports;
}
const { normalizeConversationBatch } = load('conversation-page');
const { expandConversationTextPatches } = load('conversation-text-patches');
const { ConversationLiveReader } = load('conversation-live');
const encoder = new TextEncoder();
const agent = { relay_id:'relay',raw_pane_id:'pane',pane_id:'relay::pane',server_session_id:'primary',terminal_id:'terminal',generation:1,agent_session_id:'session',agent:'pi',cwd:'/fixture' };
const caps={source:'pi_events',active_branch:true};
const page={available:true,reason:'',entries:[],hasMore:false,total:null,state:'ready',mode:'snapshot',subscriptionId:'fixture-sub',sourceRevision:'r',sequence:0,capabilities:caps};
const wait=()=>new Promise(resolve=>setImmediate(resolve));
function harness() {
  let receive, last, requests=[], applied=[], unsubs=0;
  const reader=new ConversationLiveReader({request:(_agent,revision,after,signal,subscription,optIn)=>new Promise((resolve,reject)=>{requests.push({revision,after,subscription,optIn}); receive=resolve;signal.addEventListener('abort',()=>reject(new Error('aborted')),{once:true});}),unsubscribe:()=>unsubs++,apply:(_r,entries)=>{applied.push(entries);return true;},reset:()=>{},onState:(state,tail)=>{last={state,tail};}});
  return {reader,requests,applied,get last(){return last},get unsubs(){return unsubs},async feed(raw){receive(normalizeConversationBatch(raw));await wait();}};
}
async function main(){
  const { createActivitySource } = await import(pathToFileURL(path.join(repo,'relay/pi-command-bridge/activity.mjs')).href);
  const fixtures=[];
  for (const [name,chunk,n] of [ ['short 4 KiB','0123456789abcdef'.repeat(16),16],['long 48 KiB','0123456789abcdef'.repeat(32),96],['Chinese + emoji ~48 KiB','中文🙂'.repeat(51),96] ]) {
    let leaf=null;const entries=new Map();const manager={getLeafId:()=>leaf,getEntry:id=>entries.get(id),getSessionId:()=> 'fixture'};
    const source=createActivitySource(manager);const frames=[];source.listen(frame=>frames.push(frame));
    let text='';const assistant=text=>({role:'assistant',content:[{type:'text',text}]});
    try {
      source.event('message_start',{message:assistant('')});
      for(let i=0;i<n;i++){text+=chunk;source.event('message_update',{message:assistant(text)});source.page();}
      leaf='final';entries.set(leaf,{type:'message',id:leaf,parentId:null,timestamp:'2026-12-08T00:00:00Z',message:assistant(text)});
      source.event('turn_end',{messageEntryId:leaf,toolResultEntryIds:[]});source.page();
      assert.equal(frames.length,n+1);assert.equal(frames.at(-1).entries.at(-1).text,text);
      fixtures.push({name,frames});
    }finally{source.close()}
  }
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'herdr-network-'));
  try {
    const input=path.join(dir,'input.json'),output=path.join(dir,'output.json');fs.writeFileSync(input,JSON.stringify(fixtures));
    console.log(execFileSync('go',['test','internal/app/conversation_text_patch.go','internal/app/conversation_text_wire_fixture_test.go','-run','TestConversationTextWireFixture','-v'],{cwd:repo,encoding:'utf8',env:{...process.env,GOTOOLCHAIN:'local',GO111MODULE:'off',HERDR_TEXT_WIRE_INPUT:input,HERDR_TEXT_WIRE_OUTPUT:output}}));
    const results=JSON.parse(fs.readFileSync(output,'utf8'));
    for(const result of results){
      const optimized=harness(),baseline=harness();const revision=result.frames[0].source_revision;
      for(const h of [optimized,baseline]) h.reader.observe(agent,{...page,sourceRevision:revision});
      assert.equal(optimized.requests[0].optIn,false);
      for(let i=0;i<result.frames.length;i++){
        const full={...result.original[i],subscription_id:'fixture-sub',entries:result.original[i].entries||[],remove:result.original[i].remove||[]};
        await optimized.feed(result.frames[i]);await baseline.feed(full);
        assert.deepEqual(optimized.last,baseline.last,`state mismatch ${result.name} frame ${i}`);
        assert.deepEqual(optimized.applied,baseline.applied,`commit mismatch ${result.name} frame ${i}`);
      }
      assert.equal(optimized.last.tail.length,0);assert.equal(optimized.requests[1].optIn,true);
      optimized.reader.stop();baseline.reader.stop();
      console.log(`PASS exact reconstruction for ${result.name} (${result.frames.length} batches)`);
    }
    const base={id:'live:one',role:'assistant',timestamp:'',text:'中文🙂'.repeat(80)};
    const raw={kind:'batch',subscription_id:'fixture-sub',source_revision:'r',sequence:2,entries:[],remove:[],state:'generating',capabilities:caps,text_patches:[{id:base.id,base_bytes:encoder.encode(base.text).length,append:'next🙂'}]};
    const batch=normalizeConversationBatch(raw),tail=new Map([[base.id,base]]);
    assert.equal(expandConversationTextPatches(batch,tail,true)[0].text,base.text+'next🙂');
    assert.equal(expandConversationTextPatches(batch,tail,false),null);
    assert.equal(expandConversationTextPatches(batch,new Map(),true),null);
    assert.equal(expandConversationTextPatches(batch,new Map([[base.id,{...base,text:'bad'}]]),true),null);
    assert.equal(expandConversationTextPatches({...batch,remove:[base.id]},tail,true),null);
    assert.equal(expandConversationTextPatches({...batch,entries:[base]},tail,true),null);
    assert.equal(expandConversationTextPatches({...batch,textPatches:[...batch.textPatches,...batch.textPatches]},tail,true),null);
    for(const invalid of [{...raw.text_patches[0],id:'pi:one'},{...raw.text_patches[0],base_bytes:1},{...raw.text_patches[0],append:''},{...raw.text_patches[0],append:'x'.repeat(65536)}])assert.throws(()=>normalizeConversationBatch({...raw,text_patches:[invalid]}));
    console.log('PASS parser and patch conflict/length checks (11 assertions)');
    const first={...raw,sequence:1,entries:[base],text_patches:undefined};
    for(const kind of ['wrong-base','sequence-gap','first-patch']){
      const h=harness();h.reader.observe(agent,page);
      if(kind!=='first-patch')await h.feed(first);
      const bad=kind==='wrong-base'?{...raw,text_patches:[{...raw.text_patches[0],base_bytes:900}]}:kind==='sequence-gap'?{...raw,sequence:3}:{...raw,sequence:1};
      const before=h.applied.length;await h.feed(bad);assert.equal(h.applied.length,before);assert.equal(h.reader.observing,false);assert.equal(h.unsubs,1);h.reader.stop();
      console.log(`PASS ${kind} triggers resync before applying a partial batch`);
    }
    const h=harness();h.reader.observe(agent,page);await h.feed(first);assert.equal(h.requests.at(-1).optIn,true);h.reader.pause();h.reader.resume();h.reader.observe(agent,{...page,subscriptionId:'fresh-sub'});assert.equal(h.requests.at(-1).optIn,false);h.reader.stop();console.log('PASS pause/reconnect re-establishes full-batch baseline');
    const summary=results.map(({name,full_bytes,delta_bytes,full_binary_bytes,delta_binary_bytes,patches,frames})=>({name,frames:frames.length,patches,full_bytes,delta_bytes,full_binary_bytes,delta_binary_bytes}));
    if(process.argv[2])fs.writeFileSync(process.argv[2],JSON.stringify(summary,null,2)+'\n');console.log(JSON.stringify(summary,null,2));
  }finally{fs.rmSync(dir,{recursive:true,force:true})}
}
main().catch(err=>{console.error(err);process.exitCode=1});
