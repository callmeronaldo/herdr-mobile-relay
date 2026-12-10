// Real Pi activity projection, production Go summary cache, and TS normalization.
// The extracted declarations allow isolated tests on an older Go toolchain;
// the full repository tests and real dispatcher remain separate release gates.
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { pathToFileURL } = require('node:url');
const ts = (() => { try { return require('typescript'); } catch { return require(path.join(execFileSync('npm',['root','-g'],{encoding:'utf8'}).trim(),'typescript')); } })();
const repo = path.resolve(__dirname,'../../..');
const lib = path.join(repo,'frontend/src/lib');
const modules = new Map();
function load(id) {
  if (id === '@noble/hashes/utils.js') return {bytesToHex:()=>{throw Error('unrelated UUID fallback')}};
  if (modules.has(id)) return modules.get(id).exports;
  const file=path.join(lib,id+'.ts');
  const compiled=ts.transpileModule(fs.readFileSync(file,'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.CommonJS},fileName:file,reportDiagnostics:true});
  assert.equal(compiled.diagnostics.filter(d=>d.category===ts.DiagnosticCategory.Error).length,0,file);
  const m={exports:{}};modules.set(id,m);
  new Function('require','module','exports',compiled.outputText)(specifier=>load(specifier.startsWith('.')?path.posix.normalize(path.posix.join(path.posix.dirname(id),specifier)):specifier),m,m.exports);
  return m.exports;
}
const {normalizeConversationBatch,normalizeConversationToolDetail}=load('conversation-page');
const {ToolDetailReader}=load('conversation-tool-detail');
async function main(){
  const {createActivitySource}=await import(pathToFileURL(path.join(repo,'relay/pi-command-bridge/activity.mjs')));
  const sources=['internal/conversation/reader.go','frontend/src/lib/store.ts','internal/app/conversation_live.go','frontend/src/lib/conversation-history.ts','internal/protocol/protocol.go','frontend/src/lib/types.ts','frontend/src/lib/conversation-page.ts','frontend/src/lib/conversation-live.ts'].map(name=>fs.readFileSync(path.join(repo,name),'utf8'));
  const manager={getLeafId:()=>null,getEntry:()=>undefined,getSessionId:()=> 'fixture'};
  const source=createActivitySource(manager),frames=[];
  source.listen(frame=>frames.push(frame));
  try{
    for(let i=0;i<8;i++){
      const id=`tool-${i}`;source.event('tool_execution_start',{toolCallId:id,toolName:'bash',args:{command:`cat ${i}.txt`}});
      if(i<7)source.event('tool_execution_end',{toolCallId:id,toolName:'bash',result:{content:sources[i].slice(0,8192)},isError:false});
    }
    source.page();
    for(let i=1;i<=16;i++){
      source.event('tool_execution_update',{toolCallId:'tool-7',toolName:'bash',partialResult:{content:sources[7].slice(0,i*512)}});source.page();
    }
  }finally{source.close()}
  assert.equal(frames.length,17);
  const updates=frames.slice(1);
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'herdr-tool-'));
  try{
    const input=path.join(dir,'input.json'),output=path.join(dir,'output.json');
    fs.writeFileSync(input,JSON.stringify(updates));
    const goFiles=['internal/conversation/reader.go','internal/conversation/browser.go','internal/conversation/edit_diff.go'];
    const declarations=['ToolActivity','Entry','BrowseScope','EditDiff'].map(name=>{
      const text=goFiles.map(f=>fs.readFileSync(path.join(repo,f),'utf8')).join('\n');
      const match=text.match(new RegExp(`type ${name} struct \\{[\\s\\S]*?\\n\\}`));assert.ok(match,name);return match[0];
    });
    fs.writeFileSync(path.join(dir,'types.go'),'package conversation\n'+declarations.join('\n\n')+'\n');
    for(const file of ['tool_details.go','tool_details_test.go'])fs.copyFileSync(path.join(repo,'internal/conversation',file),path.join(dir,file));
    console.log(execFileSync('go',['test','-race','-v','types.go','tool_details.go','tool_details_test.go'],{cwd:dir,encoding:'utf8',env:{...process.env,GOTOOLCHAIN:'local',GO111MODULE:'off',HERDR_TOOL_WIRE_INPUT:input,HERDR_TOOL_WIRE_OUTPUT:output}}));
    const result=JSON.parse(fs.readFileSync(output,'utf8'));
    const batch=f=>normalizeConversationBatch({...f,subscription_id:'sub',source_revision:'r',remove:f.remove||[],capabilities:{source:'pi_events',active_branch:true}},true);
    let restored=0, inline=0;
    for(let i=0;i<updates.length;i++){
      const original=batch(updates[i]), projected=batch(result.frames[i]);
      assert.equal(original.entries.length,projected.entries.length);
      for(let j=0;j<original.entries.length;j++){
        const a=original.entries[j],b=projected.entries[j];assert.equal(a.id,b.id);assert.equal(a.text,b.text);assert.equal(a.tools.length,b.tools.length);
        for(let k=0;k<a.tools.length;k++){
          const old=a.tools[k],next=b.tools[k];assert.equal(old.name,next.name);assert.equal(old.id,next.id);
          if(next.detailRef){assert.equal(next.input,'');assert.equal(next.output,'');assert.equal(next.diff,undefined);const data=normalizeConversationToolDetail(result.details[next.detailRef],true);assert.deepEqual(data,old);restored++;}
          else {assert.deepEqual(next,old);inline++;}
        }
      }
    }
    assert.equal(restored+inline,128);
    // Open only once, cancel stale in-flight work, retry explicitly, and keep a fetched snapshot.
    let state, calls=[];const reader=new ToolDetailReader(s=>state=s);
    const load=(ref,signal)=>new Promise((resolve,reject)=>calls.push({ref,signal,resolve,reject}));
    const first=reader.read('a',load);assert.equal(calls.length,1);await reader.read('a',load);assert.equal(calls.length,1);
    reader.cancel();assert.equal(calls[0].signal.aborted,true);assert.equal(state.pending,false);
    const second=reader.read('b',load);calls[0].resolve({name:'stale'});await first;assert.equal(state.ref,'b');assert.equal(state.pending,true);
    calls[1].reject(new Error('offline'));await second;assert.equal(state.error,'offline');
    const third=reader.read('b',load);calls[2].resolve({name:'read',output:'real result'});await third;assert.equal(state.tool.output,'real result');
    reader.cancel();await reader.read('b',load);assert.equal(calls.length,3);assert.equal(state.tool.output,'real result');
    console.log('PASS detail reader: deduplication, cancellation, stale result, retry, cached reopen');
    assert.throws(()=>normalizeConversationToolDetail({name:'read',detail_ref:'x'.repeat(43)}));
    const metrics={frames:updates.length,restored,inline,raw_before:result.OriginalBytes,raw_after:result.SummaryBytes,gzip_before:result.OriginalGzipBytes,gzip_after:result.SummaryGzipBytes,one_detail_gzip_bytes:result.OneDetailGzipBytes,last_batch_details_gzip_bytes:result.LastBatchDetailsGzipBytes};
    console.log(JSON.stringify(metrics,null,2));if(process.argv[2])fs.writeFileSync(process.argv[2],JSON.stringify(metrics,null,2)+'\n');
  }finally{fs.rmSync(dir,{recursive:true,force:true});}
}
main().catch(err=>{console.error(err);process.exitCode=1;});
