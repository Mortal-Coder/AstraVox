// Drive the same startup policy as the main WebView, with a simulated bridge.
const fs = require('node:fs');
const vm = require('node:vm');
const assert = require('node:assert/strict');
const prefsCode = fs.readFileSync('cmd/client/ui/prefs.js', 'utf8');
const code = fs.readFileSync('cmd/client/ui/updates.js', 'utf8');

function fakeClock() {
  const clock = {
    now: 0, next: 1, timers: new Map(),
    performance: { now: () => clock.now },
    setInterval(fn, ms) {
      const id = clock.next++;
      clock.timers.set(id, { fn, ms, next: clock.now + ms });
      return id;
    },
    clearInterval(id) { clock.timers.delete(id); },
    advance(ms) {
      const target = clock.now + ms;
      for (;;) {
        let due = null;
        for (const timer of clock.timers.values()) {
          if (timer.next <= target && (!due || timer.next < due.next)) due = timer;
        }
        if (!due) break;
        clock.now = due.next;
        due.next += due.ms;
        due.fn();
      }
      clock.now = target;
    }
  };
  return clock;
}

async function run(mode, busy = {}, interrupt = false, manual = false, outcome = 'success') {
  const requests = [], events = [];
  const gear = { classList: { toggle() {} }, removeAttribute() {} };
  const clock = fakeClock();
  const context = vm.createContext({
    prefs: { updateMode: mode }, sessionStorage: {}, nativeShell: true, ready: true,
    session: null, testing: false, acquiring: false, autoTimer: null, ...busy,
    ticket: 'local', $: () => gear, TextDecoderStream, bus: { postMessage(m) { events.push(m); } }, render() {},
    performance: clock.performance, setInterval: clock.setInterval, clearInterval: clock.clearInterval,
    async fetch(url) {
      const action = url.split('/').pop();
      requests.push(action);
      if (action === 'download' && interrupt) {
        vm.runInContext('session={};publishUpdate();session=null;publishUpdate()', context);
      }
      if (action === 'download') {
        const steps = [
          { phase: 'preparing' }, { phase: 'downloading', total: 8 },
          { phase: 'downloading', received: 3, total: 8 },
          { phase: 'downloading', received: 8, total: 8 },
          { phase: 'verifying', received: 8, total: 8 }
        ];
        if (outcome === 'success') steps.push({ phase: 'verified', version: '2.0.0' });
        if (outcome === 'error') steps.push({ error: '校验失败' });
        const bytes = Buffer.from(steps.map(m => JSON.stringify(m) + '\n').join(''));
        return new Response(new ReadableStream({ start(c) {
          c.enqueue(bytes.subarray(0, 15)); c.enqueue(bytes.subarray(15, bytes.length - 5));
          c.enqueue(bytes.subarray(bytes.length - 5)); c.close();
        } }));
      }
      return { ok: true, json: async () => ({ version: '2.0.0' }) };
    }
  });
  vm.runInContext(prefsCode, context);
  vm.runInContext(code, context);
  vm.runInContext('startUpdates();startUpdates()', context);
  if (manual) {
    await vm.runInContext('checkUpdate()', context);
    await vm.runInContext('installClient()', context);
  }
  await new Promise(resolve => setImmediate(resolve));
  if (requests.includes('download')) {
    assert.deepEqual(events.filter(e => e.phase === 'downloading').map(e => e.percent), [0, 37, 100]);
    assert.ok(events.some(e => e.phase === 'verifying' && e.percent === 100));
    if (outcome !== 'success') {
      assert.equal(events.at(-1).phase, 'error');
      assert.equal(events.at(-1).percent, 0);
      if (outcome === 'error') assert.equal(events.at(-1).message, '校验失败');
    }
  }
  assert.equal(clock.timers.size, 0, 'completed or failed updates must not leave a speed timer');
  return requests;
}

async function testSpeedAndRetry() {
  const events = [], requests = [];
  const clock = fakeClock();
  const gear = { classList: { toggle() {} }, removeAttribute() {} };
  const stream = new TransformStream();
  const context = vm.createContext({
    prefs: { updateMode: 'manual' }, sessionStorage: {}, nativeShell: true, ready: true,
    session: null, testing: false, acquiring: false, autoTimer: null, ticket: 'local',
    $: () => gear, TextDecoderStream, bus: { postMessage(m) { events.push(m); } }, render() {},
    performance: clock.performance, setInterval: clock.setInterval, clearInterval: clock.clearInterval,
    async fetch(url) {
      const action = url.split('/').pop();
      requests.push(action);
      if (action === 'download') return { ok: true, body: stream.readable };
      return { ok: true, json: async () => ({}) };
    }
  });
  vm.runInContext(prefsCode, context);
  vm.runInContext(code, context);
  vm.runInContext("update.version='2.0.0';update.phase='available';", context);
  const installing = vm.runInContext('installClient()', context);
  await new Promise(resolve => setImmediate(resolve));
  const writer = stream.writable.getWriter();
  const push = async message => {
    await writer.write(Buffer.from(JSON.stringify(message) + '\n'));
    await new Promise(resolve => setImmediate(resolve));
  };
  const last = () => events.at(-1);

  await push({ phase: 'preparing' });
  await push({ phase: 'downloading', total: 0, received: 0 });
  assert.equal(last().phase, 'downloading', JSON.stringify(last()));
  assert.equal(last().speedKnown, false, 'speed before a usable sample');
  clock.advance(500);
  await push({ phase: 'downloading', total: 0, received: 1048576 });
  assert.equal(last().total, 0, 'unknown total must be accepted');
  assert.equal(last().percent, 0);
  assert.ok(last().speedKnown && Math.abs(last().speed - 2 * 1048576) < 1, 'two MiB/s over half a second');

  // A fresh source starts from zero. The preparing event must clear the old
  // bytes, speed and timer before known progress is accepted again.
  await push({ phase: 'preparing' });
  assert.equal(last().phase, 'preparing');
  assert.equal(last().received, 0);
  assert.equal(last().speedKnown, false);
  assert.equal(last().speed, 0);
  assert.equal(clock.timers.size, 0, 'old speed timer must be cleared');
  await push({ phase: 'downloading', total: 4194304, received: 0 });
  clock.advance(250);
  await push({ phase: 'downloading', total: 4194304, received: 2097152 });
  assert.ok(last().speedKnown && Math.abs(last().speed - 8 * 1048576) < 1, 'fallback speed is measured from zero');
  clock.advance(3500);
  assert.equal(last().speedKnown, true);
  assert.equal(last().speed, 0, 'stalled transfer must decay to zero');
  assert.equal(clock.timers.size, 1);
  await push({ phase: 'verifying', received: 4194304, total: 4194304 });
  assert.equal(last().phase, 'verifying');
  assert.equal(last().speedKnown, false);
  assert.equal(last().speed, 0);
  assert.equal(clock.timers.size, 0, 'verification must stop speed updates');
  await push({ phase: 'verified', version: '2.0.0' });
  await writer.close();
  await installing;
  assert.deepEqual(requests, ['download', 'install']);
  assert.equal(events.at(-1).phase, 'installing');
  assert.equal(events.at(-1).speedKnown, false);

  const format = expression => vm.runInContext(expression, context);
  assert.equal(format('formatRate(0)'), '0 B/s');
  assert.equal(format('formatRate(1536)'), '1.50 KiB/s');
  assert.equal(format('formatRate(2*1048576)'), '2.00 MiB/s');
  assert.equal(format('formatBytes(0)'), '0 B');
  assert.equal(format('formatBytes(1536)'), '1.5 KiB');
  console.log('PASS download speed, unknown totals, fallback reset and stalled speed');
}

(async () => {
  assert.deepEqual(await run('manual'), []);
  assert.deepEqual(await run('check'), ['check']);
  assert.deepEqual(await run('auto'), ['check', 'download', 'install']);
  assert.deepEqual(await run('manual', {}, false, true), ['check', 'download', 'install']);
  for (const busy of [{ session: {} }, { testing: true }, { acquiring: true }, { autoTimer: 1 }, { fileTransfer: { busy: () => true } }]) {
    assert.deepEqual(await run('auto', busy), ['check']);
    assert.deepEqual(await run('manual', busy, false, true), ['check']);
  }
  assert.deepEqual(await run('auto', {}, true), ['check', 'download', 'discard']);
  for (const end of ['error', 'truncated']) {
    assert.deepEqual(await run('manual', {}, false, true, end), ['check', 'download']);
  }
  console.log('PASS streamed progress, split messages, verification and incomplete streams');
  console.log('PASS update modes, busy interlock and interrupted downloads');
  await testSpeedAndRetry();
})().catch(e => { console.error(e); process.exitCode = 1; });
