// Drive the same startup policy as the main WebView, with a simulated bridge.
const fs = require('node:fs');
const vm = require('node:vm');
const assert = require('node:assert/strict');
const code = fs.readFileSync('cmd/client/ui/updates.js', 'utf8');

async function run(mode, busy = {}, interrupt = false, manual = false, outcome = 'success') {
  const requests = [], events=[];
  const gear = { classList: { toggle() {} } };
  const context = vm.createContext({
    prefs: { updateMode: mode }, sessionStorage: {}, nativeShell: true, ready: true,
    session: null, testing: false, acquiring: false, autoTimer: null, ...busy,
    ticket: 'local', $: () => gear, TextDecoderStream, bus: { postMessage(m) {events.push(m)} }, render() {},
    async fetch(url) {
      const action = url.split('/').pop();
      requests.push(action);
      if (action === 'download' && interrupt) {
        vm.runInContext('session={};publishUpdate();session=null;publishUpdate()', context);
      }
      if(action==='download'){
        const steps=[
          {phase:'preparing'}, {phase:'downloading',total:8},
          {phase:'downloading',received:3,total:8},
          {phase:'downloading',received:8,total:8},
          {phase:'verifying',received:8,total:8}
        ];
        if(outcome==='success')steps.push({phase:'verified',version:'2.0.0'});
        if(outcome==='error')steps.push({error:'校验失败'});
        const bytes=Buffer.from(steps.map(m=>JSON.stringify(m)+'\n').join(''));
        return new Response(new ReadableStream({start(c){
          c.enqueue(bytes.subarray(0,15));c.enqueue(bytes.subarray(15,bytes.length-5));
          c.enqueue(bytes.subarray(bytes.length-5));c.close();
        }}));
      }
      return { ok: true, json: async () => ({ version: '2.0.0' }) };
    }
  });
  vm.runInContext(code, context);
  vm.runInContext('startUpdates();startUpdates()', context);
  if (manual) {
    await vm.runInContext('checkUpdate()', context);
    await vm.runInContext('installClient()', context);
  }
  await new Promise(resolve => setImmediate(resolve));
  if(requests.includes('download')){
    assert.deepEqual(events.filter(e=>e.phase==='downloading').map(e=>e.percent),[0,37,100]);
    assert.ok(events.some(e=>e.phase==='verifying'&&e.percent===100));
    if(outcome!=='success'){
      assert.equal(events.at(-1).phase,'error');
      assert.equal(events.at(-1).percent,0);
      if(outcome==='error')assert.equal(events.at(-1).message,'校验失败');
    }
  }
  return requests;
}

(async () => {
  assert.deepEqual(await run('manual'), []);
  assert.deepEqual(await run('check'), ['check']);
  assert.deepEqual(await run('auto'), ['check','download','install']);
  assert.deepEqual(await run('manual', {}, false, true), ['check','download','install']);
  for (const busy of [{session:{}}, {testing:true}, {acquiring:true}, {autoTimer:1}]) {
    assert.deepEqual(await run('auto',busy), ['check']);
    assert.deepEqual(await run('manual',busy,false,true), ['check']);
  }
  assert.deepEqual(await run('auto',{},true), ['check','download','discard']);
  for(const end of ['error','truncated'])assert.deepEqual(await run('manual',{},false,true,end),['check','download']);
  console.log('PASS streamed progress, split messages, verification and incomplete streams');
  console.log('PASS update modes, busy interlock and interrupted downloads');
})().catch(e => { console.error(e); process.exitCode=1; });
