// Drive the same startup policy as the main WebView, with a simulated bridge.
const fs = require('node:fs');
const vm = require('node:vm');
const assert = require('node:assert/strict');
const code = fs.readFileSync('cmd/client/ui/updates.js', 'utf8');

async function run(mode, busy = {}, interrupt = false, manual = false) {
  const requests = [];
  const gear = { classList: { toggle() {} } };
  const context = vm.createContext({
    prefs: { updateMode: mode }, sessionStorage: {}, nativeShell: true, ready: true,
    session: null, testing: false, acquiring: false, autoTimer: null, ...busy,
    ticket: 'local', $: () => gear, bus: { postMessage() {} }, render() {},
    async fetch(url) {
      const action = url.split('/').pop();
      requests.push(action);
      if (action === 'download' && interrupt) {
        vm.runInContext('session={};publishUpdate();session=null;publishUpdate()', context);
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
  console.log('PASS update modes, busy interlock and interrupted downloads');
})().catch(e => { console.error(e); process.exitCode=1; });
