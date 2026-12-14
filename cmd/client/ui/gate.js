// Mono speech gate. Analyze an 8 ms envelope and keep a short pre-roll so
// crossing the threshold does not cut off the start of a word.
class SpeechGate extends AudioWorkletProcessor {
  constructor(){
    super();
    this.ring=new Float32Array(Math.round(sampleRate*.024));
    this.pos=0;this.energy=0;this.remaining=0;this.gate=0;this.scale=1;
    this.refresh=0;this.peak=0;this.smart=false;this.limit=true;this.active=false;
    this.decay=Math.exp(-1/(.008*sampleRate));
    this.release=Math.exp(-1/(.09*sampleRate));
    this.port.onmessage=({data:m})=>{
      if(this.smart!==m.smart||m.reset){
        this.remaining=this.energy=this.gate=0;this.ring.fill(0);this.scale=1;
      }
      this.smart=m.smart;this.limit=m.limit;this.active=m.active;
      this.threshold=10**(m.db/10);
      this.hang=Math.round(sampleRate*m.hold/1000)+this.ring.length;
    };
  }
  process(inputs,outputs){
    const src=inputs[0][0],dst=outputs[0][0];
    for(let i=0;i<dst.length;i++){
      const x=src?.[i]||0;
      this.energy=this.energy*this.decay+x*x*(1-this.decay);
      let v=x;
      if(this.smart){
        if(this.energy>=this.threshold*(this.remaining ? .40 : 1))this.remaining=this.hang;
        else if(this.remaining>0)this.remaining--;
        this.gate=this.remaining?Math.min(1,this.gate+1/(sampleRate*.003)):Math.max(0,this.gate-1/(sampleRate*.009));
        v=this.ring[this.pos]*this.gate;
        this.ring[this.pos]=x;this.pos=(this.pos+1)%this.ring.length;
      }
      // Instant attack with a smooth recovery. Limit the processed peak to -1.1 dBFS.
      const abs=Math.abs(v);
      this.scale=this.limit?Math.min(abs>.88 ? .88/abs : 1,1-(1-this.scale)*this.release):1;
      dst[i]=this.active?v*this.scale:0;
      this.peak=Math.max(this.peak,Math.abs(dst[i]));
    }
    if((this.refresh+=dst.length)>sampleRate*.08){
      this.port.postMessage({db:10*Math.log10(Math.max(this.energy,1e-10)),open:this.active&&(!this.smart||this.gate>.05),peak:this.peak});
      this.peak=this.refresh=0;
    }
    return true;
  }
}
registerProcessor('speech-gate',SpeechGate);
