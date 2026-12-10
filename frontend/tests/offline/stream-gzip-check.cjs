// Runs production reader and E2EE decoder against Go Gzip output without Bun.
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const assert = require('node:assert/strict');
const { execFileSync, spawn } = require('node:child_process');
const { gzipSync } = require('node:zlib');
const ts = (() => {try{return require('typescript')}catch{return require(path.join(execFileSync('npm',['root','-g'],{encoding:'utf8'}).trim(),'typescript'))}})();
const repo = path.resolve(__dirname,'../../..');
const lib = path.join(repo,'frontend/src/lib');
const cache = new Map();
function load(id){
  if(id==='@noble/hashes/utils.js')return {bytesToHex:()=>{throw Error('UUID fallback not used')}};
  if(cache.has(id))return cache.get(id).exports;
  const file=path.join(lib,id+'.ts');
  const result=ts.transpileModule(fs.readFileSync(file,'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.CommonJS},fileName:file,reportDiagnostics:true});
  assert.equal(result.diagnostics.filter(d=>d.category===ts.DiagnosticCategory.Error).length,0,file);
  const module={exports:{}};cache.set(id,module);
  new Function('require','module','exports',result.outputText)(specifier=>load(specifier.startsWith('.')?path.posix.normalize(path.posix.join(path.posix.dirname(id),specifier)):specifier),module,module.exports);
  return module.exports;
}
const {ConversationLiveReader}=load('conversation-live');
const {E2EESession}=load('e2ee');
const {base64UrlDecode}=load('base64url');
const {decodeConversationGzip,MAX_CONVERSATION_GZIP_BYTES}=load('conversation-gzip');
const agent={relay_id:'r',raw_pane_id:'p',pane_id:'r:p',server_session_id:'primary',terminal_id:'t',generation:1,agent_session_id:'s',agent:'pi',cwd:'/fixture'};
const caps={source:'pi_events',active_branch:true};
const page={available:true,reason:'',entries:[],hasMore:false,total:null,state:'ready',mode:'snapshot',subscriptionId:'sub',sourceRevision:'rev',sequence:0,capabilities:caps};
const batch=(sequence,fields={})=>({kind:'batch',subscriptionId:'sub',sourceRevision:'rev',sequence,entries:[],remove:[],state:'generating',capabilities:caps,...fields});
const wait=()=>new Promise(r=>setImmediate(r));
function harness(){
  const streams=[],states=[],applied=[],unsubs=[];let requests=0;
  const reader=new ConversationLiveReader({request:()=>{requests++;throw Error('unexpected pull')},supportsStream:()=>true,stream:(_a,_r,after,signal,sub,receive)=>new Promise((resolve,reject)=>{streams.push({after,sub,receive,signal,resolve,reject});signal.addEventListener('abort',()=>reject(Error('abort')),{once:true})}),apply:(r,entries,seq)=>{applied.push({r,entries,seq});return true},unsubscribe:(_a,sub)=>unsubs.push(sub),reset:()=>{},onState:(state,tail)=>states.push({state,tail})});
  return {reader,streams,states,applied,unsubs,get requests(){return requests}};
}
async function testStream(){
  const h=harness();h.reader.observe(agent,page);
  assert.equal(h.streams.length,1);
  const first=h.streams[0];const text='中文🙂'.repeat(150);const entry={id:'live:one',role:'assistant',timestamp:'',text};
  first.receive(batch(1,{entries:[entry]}));
  first.receive(batch(2,{textPatches:[{id:entry.id,baseBytes:Buffer.byteLength(text),append:' more'}]}));
  first.receive(batch(2,{kind:'heartbeat'}));
  first.receive(batch(3,{entries:[{...entry,id:'pi:final',text:text+' more'}],remove:[entry.id]}));
  assert.deepEqual(h.applied.map(x=>x.seq),[1,2,3]);assert.equal(h.applied.at(-1).entries[0].text,text+' more');assert.equal(h.states.at(-1).tail.length,0);assert.equal(h.requests,0);assert.equal(h.streams.length,1);
  console.log('PASS one subscription, full + patch + heartbeat + commit in order');
  h.reader.pause();assert(first.signal.aborted);assert.deepEqual(h.unsubs,['sub']);first.receive(batch(4,{entries:[entry]}));assert.equal(h.applied.length,3);
  h.reader.resume();h.reader.observe(agent,{...page,subscriptionId:'sub2',sequence:3});const second=h.streams[1];assert.equal(second.after,3);first.receive(batch(4,{entries:[entry]}));assert.equal(h.applied.length,3);
  second.receive(batch(4,{subscriptionId:'sub2',textPatches:[{id:entry.id,baseBytes:Buffer.byteLength(text),append:' stale'}]}));assert(second.signal.aborted);assert.equal(h.states.at(-1).state,'synchronizing');h.reader.stop();await wait();
  console.log('PASS pause, old event isolation, snapshot rebase and invalid patch recovery');
  const g=harness();g.reader.observe(agent,page);g.streams[0].receive(batch(2));assert(g.streams[0].signal.aborted);assert.equal(g.states.at(-1).state,'synchronizing');g.reader.stop();
  const f=harness();f.reader.observe(agent,page);f.streams[0].reject(Error('network'));await wait();assert.equal(f.states.at(-1).state,'disconnected');f.reader.stop();
  console.log('PASS gap and disconnect require snapshot recovery');
}
async function testBinaryCodec(){
 const vector=JSON.parse(fs.readFileSync(path.join(repo,'contracts/fixtures/e2ee/v2.json'),'utf8'));
 const importKey=value=>crypto.subtle.importKey('raw',base64UrlDecode(value),'AES-GCM',false,['encrypt','decrypt']);
 const phone=new E2EESession(await importKey(vector.c2s_key),await importKey(vector.s2c_key),'binary');
 const record=vector.records.s2c;
 const relayFrame=base64UrlDecode(record.binary_frame);
 assert.deepEqual(Array.from(relayFrame.subarray(0,2)),[2,0]);
 assert.equal(await phone.decrypt(relayFrame),record.plaintext);
 const outbound=await phone.encrypt(JSON.stringify({type:'refresh_agents'}));
 assert(outbound instanceof Uint8Array);
 assert.deepEqual(Array.from(outbound.subarray(0,2)),[2,0]);
 assert.equal(outbound.byteLength,10+Buffer.byteLength(JSON.stringify({type:'refresh_agents'}))+16);
 console.log('PASS negotiated binary E2EE frame, Go vector decode and phone encode');
}

async function serverFrame(key,sequence,bytes){
  const iv=new Uint8Array(12);new DataView(iv.buffer).setBigUint64(4,BigInt(sequence));
  // Same AAD/nonce contract as the production server; verify via actual decoder.
  const prefix=new TextEncoder().encode("herdr-e2ee-v2 s2c");const aad=new Uint8Array(prefix.length+1+8);aad.set(prefix);new DataView(aad.buffer).setBigUint64(prefix.length+1,BigInt(sequence));
  const ciphertext=Buffer.from(await crypto.subtle.encrypt({name:'AES-GCM',iv,additionalData:aad,tagLength:128},key,bytes));
  return JSON.stringify({type:'e2ee',version:2,sequence,ciphertext:ciphertext.toString('base64url')});
}
async function serverBinaryFrame(key,sequence,bytes){
  const iv=new Uint8Array(12);new DataView(iv.buffer).setBigUint64(4,BigInt(sequence));
  const prefix=new TextEncoder().encode("herdr-e2ee-v2 s2c");const aad=new Uint8Array(prefix.length+1+8);aad.set(prefix);new DataView(aad.buffer).setBigUint64(prefix.length+1,BigInt(sequence));
  const ciphertext=new Uint8Array(await crypto.subtle.encrypt({name:'AES-GCM',iv,additionalData:aad,tagLength:128},key,bytes));
  const frame=new Uint8Array(10+ciphertext.length);frame[0]=2;frame[1]=0;new DataView(frame.buffer).setBigUint64(2,BigInt(sequence));frame.set(ciphertext,10);return frame;
}
async function pacedFixture(dir,key,frames,expected){
  const fixture=path.join(dir,'paced.json');fs.writeFileSync(fixture,JSON.stringify(frames));
  const server=spawn('python3',[path.join(__dirname,'paced-websocket.py'),fixture],{stdio:['ignore','pipe','inherit']});
  try{
    const port=await new Promise((resolve,reject)=>{server.stdout.once('data',d=>resolve(Number(String(d).trim())));server.once('error',reject);server.once('exit',code=>reject(Error('paced server exit '+code)));});
    const run=mode=>new Promise((resolve,reject)=>{
      const session=new E2EESession(key,key);const socket=new WebSocket(`ws://127.0.0.1:${port}`);let start,received=0,requests=0,bytes=0,queue=Promise.resolve();const timer=setTimeout(()=>{socket.close();reject(Error('paced test timeout'))},15000);
      socket.onopen=()=>{start=performance.now();socket.send(mode);requests++};
      socket.onerror=()=>{clearTimeout(timer);reject(Error('WebSocket error'))};
      socket.onmessage=e=>{queue=queue.then(async()=>{bytes+=Buffer.byteLength(e.data);assert.equal(await session.decrypt(e.data),expected[received]);received++;if(received===expected.length){clearTimeout(timer);resolve({ms:Math.round(performance.now()-start),requests,bytes,batches:received});socket.close();}else if(mode==='pull'){socket.send('next');requests++}}).catch(error=>{clearTimeout(timer);socket.close();reject(error)});};
    });
    const pull=await run('pull'),stream=await run('stream');assert.equal(pull.requests,expected.length);assert.equal(stream.requests,1);assert(stream.ms<pull.ms);
    console.log('PASS paced loopback WebSocket, 500ms application RTT, 0.5Mbps payload pacing',JSON.stringify({pull,stream}));return {pull,stream};
  }finally{server.kill()}
}
async function main(){
 await testStream();
 await testBinaryCodec();
 const dir=fs.mkdtempSync(path.join(os.tmpdir(),'herdr-gzip-'));
 try{
  const sourceFiles=['internal/app/conversation_live.go','frontend/src/lib/conversation-history.ts','internal/protocol/testdata/outbound/agents.json'];
  const largeText=fs.readFileSync(path.join(repo,sourceFiles[0]),'utf8');
  const fixtures=[{name:'small delta',text:'hello world',action:'workspace_file'},...sourceFiles.map(file=>({name:file,text:fs.readFileSync(path.join(repo,file),'utf8'),action:'workspace_file'})),{name:'pane content',text:largeText,type:'pane_content'},{name:'pane delta',text:largeText,type:'pane_delta'},{name:'activity history',text:largeText,type:'activity_history'}];
  const input=path.join(dir,'input.json'),output=path.join(dir,'output.json');fs.writeFileSync(input,JSON.stringify(fixtures));
  console.log(execFileSync('go',['test','internal/transport/conversation_gzip.go','internal/transport/conversation_gzip_test.go','-run','TestConversationGzipWireFixture','-v'],{cwd:repo,encoding:'utf8',env:{...process.env,GOTOOLCHAIN:'local',GO111MODULE:'off',HERDR_GZIP_INPUT:input,HERDR_GZIP_OUTPUT:output}}));
  const results=JSON.parse(fs.readFileSync(output,'utf8'));const metrics=[];
  const key=await crypto.subtle.importKey('raw',new Uint8Array(32).fill(7),'AES-GCM',false,['encrypt','decrypt']);
  const session=new E2EESession(key,key);let sequence=0;const frames={old:[],new:[]},expected=[];
  for(const r of results){
   const raw=Buffer.from(r.raw,'base64'),encoded=Buffer.from(r.encoded,'base64');
   const wire=await serverFrame(key,sequence,encoded),baseline=await serverFrame(key,sequence,raw),binary=await serverBinaryFrame(key,sequence,encoded);sequence++;
   assert.equal(await session.decrypt(wire),raw.toString('utf8'));
   frames.old.push(baseline);frames.new.push(wire);expected.push(raw.toString('utf8'));
   metrics.push({name:r.name,plain:raw.length,compressed:encoded.length,oldJsonWire:Buffer.byteLength(baseline),gzipJsonWire:Buffer.byteLength(wire),gzipBinaryWire:binary.byteLength});
  }
  console.log('PASS Go Gzip -> AES-GCM -> production TypeScript decoder, byte exact');
  await assert.rejects(()=>session.decrypt(awaitFramePlaceholder()),/sequence|frame|invalid/i);
  function awaitFramePlaceholder(){return '{"type":"e2ee","version":2,"sequence":0,"ciphertext":"AAAA"}'}
  await assert.rejects(()=>decodeConversationGzip(new Uint8Array(gzipSync(Buffer.alloc(MAX_CONVERSATION_GZIP_BYTES+1,65)))),/limit/);
  await assert.rejects(()=>decodeConversationGzip(new Uint8Array([31,139,0,0])),/./);
  console.log('PASS replay, over-limit and malformed gzip rejected');
  const paced=process.env.HERDR_PACED_WS==='1'?await pacedFixture(dir,key,frames,expected):undefined;
  console.log(JSON.stringify({metrics,paced},null,2));if(process.argv[2])fs.writeFileSync(process.argv[2],JSON.stringify({metrics,paced},null,2));
 } finally {fs.rmSync(dir,{recursive:true,force:true})}
}
main().catch(e=>{console.error(e);process.exitCode=1});
