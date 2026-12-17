const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');

const context={};
vm.createContext(context);
vm.runInContext(fs.readFileSync(path.join(__dirname,'../cmd/client/ui/rooms.js'),'utf8'),context);
const {roomMode,savedCapacity,roomError,MODE_BUTTONS}=vm.runInContext('({roomMode,savedCapacity,roomError,MODE_BUTTONS})',context);

assert.deepEqual(Array.from(MODE_BUTTONS,([,capacity])=>capacity),[2,4,5]);
assert.deepEqual([2,4,5].map(capacity=>roomMode(capacity).bitrate),[32000,20000,16000]);
assert.equal(roomMode(5).minServer,'1.4.0');
for(const capacity of [0,1,3,6,null])assert.equal(roomMode(capacity),null);
for(const [saved,expected] of [['2',2],['4',4],['5',5],[undefined,2],['3',2],['bad',2]])assert.equal(savedCapacity(saved),expected);
assert.match(roomError(2),/双人房/);
assert.match(roomError(4),/四人房/);
assert.match(roomError(5),/五人房/);
console.log('mode checks passed');
