// Exercise the actual worklet with deterministic float blocks, independent of
// OS audio input or the WebRTC encoder.
const assert = require('node:assert/strict');
global.sampleRate=48000;
global.AudioWorkletProcessor=class{constructor(){this.port={postMessage(){}}}};
let Gate;
global.registerProcessor=(name,processor)=>{assert.equal(name,'speech-gate');Gate=processor};
require('../cmd/client/ui/gate.js');
const params={smart:false,limit:true,active:true,db:-40,hold:350};
let g=new Gate();
function setup(opts={}){g.port.onmessage({data:{...params,...opts}})}
function block(amplitude){
 const a=Float32Array.from({length:128},(_,i)=>(i%2===0?1:-1)*amplitude);
 const out=new Float32Array(128);
 g.process([[a]],[[out]]);
 return Math.max(...out.map(Math.abs));
}
setup();
for(let i=0;i<300;i++)assert(block(i%3===0?1.8:.7)<=.88001);
assert(Math.abs(block(3)-.88)<1e-5);
for(let i=0;i<400;i++)block(.5);
assert(block(.5)>.499);
setup({limit:false});assert(block(1.5)>1.49);
console.log('PASS peak ceiling and recovery at 48 kHz');
g=new Gate();setup({smart:true});
for(let i=0;i<100;i++)assert.equal(block(.003),0);
for(let i=0;i<15;i++)block(.3);
assert(block(.3)>.29);
for(let i=0;i<120;i++)block(.001);
assert(block(.001)>.0009);
for(let i=0;i<85;i++)block(.001);
assert.equal(block(.001),0);
setup({smart:true,active:false,reset:true});assert.equal(block(1),0);
console.log('PASS gate, hysteresis, delay, inactive output');
