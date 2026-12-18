// Manual, non-trickle signaling. Keep only UDP direct candidates in shared SDP.
const encoder=new TextEncoder(), decoder=new TextDecoder('utf-8',{fatal:true});
const kinds={offer:'AVV1-I.',answer:'AVV1-A.'};
export const compact=s=>s.replace(/\s/g,'');
const invalid='连接码无效或不完整，请重新复制整段。';
function check(ok, msg=invalid){ if(!ok) throw Error(msg) }

async function transform(bytes,compress){
  const codec=compress ? new CompressionStream('deflate') : new DecompressionStream('deflate');
  const reader=new Blob([bytes]).stream().pipeThrough(codec).getReader();
  const parts=[];
  let total=0;
  try{
    while(true){
      const {done,value}=await reader.read();
      if(done) break;
      total+=value.length;
      check(total<=32768);
      parts.push(value);
    }
    return new Uint8Array(await new Blob(parts).arrayBuffer());
  }finally{await reader.cancel().catch(()=>{})}
}
function isUDP(line){
  return /^a=candidate:[^ ]+ 1 udp \d+ [^ ]+ \d+ typ (host|srflx|prflx)( |$)/i.test(line);
}
export function candidates(sdp){
  const lines=sdp.split(/\r?\n/).filter(isUDP);
  return {total:lines.length,mapped:lines.filter(x=>/ typ (srflx|prflx)/.test(x)).length};
}
function validate(sdp){
  check(typeof sdp==='string' && sdp.length<32000 && sdp.startsWith('v=0\r\n'));
  const lines=sdp.split(/\r?\n/), media=lines.filter(x=>x.startsWith('m='));
  check(media.length===2 && media[0].includes('m=audio ') && media[0].includes('UDP/TLS/RTP/SAVPF') &&
    media[1].startsWith('m=application ') && media[1].includes('UDP/DTLS/SCTP'));
  check(lines.some(x=>/^a=fingerprint:sha-256 /i.test(x)) && /a=rtpmap:\d+ opus\/48000/i.test(sdp));
  const all=lines.filter(x=>/^a=candidate:/i.test(x));
  check(all.length>0 && all.length<=80 && all.every(isUDP));
  for(const line of all){
    const [, , , ,addr,port]=line.split(' ');
    check(Number(port)>=1024 && Number(port)<=65535 &&
      (/^[\da-f:.]+$/i.test(addr)||/^[a-z\d-]+\.local$/i.test(addr)));
  }
}
export async function encode(type,sdp,id){
  const clean=sdp.split(/\r?\n/).filter(x=>!x.startsWith('a=candidate:')||isUDP(x)).join('\r\n');
  validate(clean);
  const bytes=await transform(encoder.encode(JSON.stringify([id,clean])),true);
  return kinds[type]+btoa(String.fromCharCode(...bytes)).replaceAll('+','-').replaceAll('/','_').replace(/=+$/,'');
}
export async function decode(raw,type,expected){
  const code=compact(raw);
  check(code.length<=24000 && code.startsWith(kinds[type]),
    type==='offer'?'请粘贴队友的 AVV1-I 邀请码。':'请粘贴队友返回的 AVV1-A 应答码。');
  let id,sdp;
  try{
    const binary=atob(code.slice(kinds[type].length).replaceAll('-','+').replaceAll('_','/'));
    [id,sdp]=JSON.parse(decoder.decode(await transform(Uint8Array.from(binary,c=>c.charCodeAt(0)),false)));
    check(typeof id==='string' && /^[0-9a-f]{24}$/.test(id));
    validate(sdp);
  }catch{throw Error(invalid)}
  check(!expected||id===expected,'应答码属于另一通邀请，请让队友使用本次邀请码。');
  return {id,description:{type,sdp}};
}

export async function gather(pc,description){
  await pc.setLocalDescription(description);
  if(pc.iceGatheringState!=='complete'){
    await new Promise(resolve=>{
      const done=()=>{clearTimeout(timer);pc.removeEventListener('icegatheringstatechange',change);resolve()};
      const change=()=>{if(pc.iceGatheringState==='complete')done()};
      const timer=setTimeout(done,8000);
      pc.addEventListener('icegatheringstatechange',change);
      change();
    });
  }
  const sdp=pc.localDescription?.sdp||'';
  check(candidates(sdp).total,'未收集到 UDP 地址，请检查网卡、浏览器和 STUN 设置。');
  return sdp;
}

// Only numeric counters and whitelisted transport labels leave the stats object.
const ms=x=>Number.isFinite(x)?Math.round(x*10000)/10:null;
export async function sample(pc,seconds){
  const stats=await pc.getStats(), list=Array.from(stats.values());
  const get=type=>list.find(v=>v.type===type && (!v.kind||v.kind==='audio'));
  const incoming=get('inbound-rtp'),outgoing=get('outbound-rtp');
  const pair=stats.get(get('transport')?.selectedCandidatePairId)||
    list.find(v=>v.type==='candidate-pair'&&v.nominated&&v.state==='succeeded');
  const local=stats.get(pair?.localCandidateId),remote=stats.get(pair?.remoteCandidateId);
  const received=incoming?.packetsReceived||0,lost=Math.max(0,incoming?.packetsLost||0);
  const codec=stats.get(incoming?.codecId||outgoing?.codecId)?.mimeType;
  const label=c=>['host','srflx','prflx','relay'].includes(c?.candidateType)?c.candidateType:'?';
  return {
    seconds, path:pair?(local?.protocol==='udp'?'UDP':'?')+' · '+label(local)+' → '+label(remote):null,
    codec:codec==='audio/opus'?'Opus':null,
    rttMS:ms(pair?.currentRoundTripTime),jitterMS:ms(incoming?.jitter),
    sent:outgoing?.packetsSent||0,received,lost,
    lossPct:received+lost?Math.round(10000*lost/(received+lost))/100:null,
    concealedSamples:incoming?.concealedSamples??null
  };
}
