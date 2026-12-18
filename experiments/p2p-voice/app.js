import {decode,encode,gather,candidates,sample} from './rtc.js';
const $=id=>document.getElementById(id);
const audio=$('audio'),effects=['echoCancellation','noiseSuppression','autoGainControl'];
const token=location.hash.slice(1)||sessionStorage.voiceToken;
sessionStorage.voiceToken=token;
history.replaceState(null,'','/');
let server='',role='host',call=null,report=null,ready=false,exited=false;
const show=(id,visible)=>$(id).hidden=!visible;
const notice=text=>{$('notice').textContent=text;show('notice',!!text)};
const label=(id,text)=>$(id).querySelector('span').textContent=text;
const stop=stream=>stream?.getTracks().forEach(track=>track.stop());
const now=()=>new Date().toISOString();
const duration=s=>Math.max(0,Math.floor((performance.now()-s.started)/1000));
const time=n=>[Math.floor(n/60),n%60].map(v=>String(v).padStart(2,'0')).join(':');

async function api(path){
  const res=await fetch('/'+path,{method:'POST',headers:{Authorization:'Bearer '+token}});
  if(!res.ok) throw Error('本机启动器拒绝连接');
  if(res.status!==204) return res.json();
}
async function heartbeat(){
  if(exited)return;
  try{
    const info=await api('heartbeat');
    if(!ready&&!exited){
      if(!window.RTCPeerConnection||!window.CompressionStream||!navigator.mediaDevices||!window.AudioContext){
        notice('请使用新版 Edge 或 Chrome 打开本机页面。');return;
      }
      server=info.stun;ready=true;render();devices();
    }
  }catch{if(!exited)notice('本机启动器已停止。请退出页面并重新启动程序。')}
}
function render(){
  const s=call,phase=s?.phase||'idle',idle=!s,live=phase==='live',testing=phase==='test';
  const setup=phase==='preparing'||phase==='gathering',wait=['offer','answer','connecting','retry'].includes(phase);
  const host=role==='host',listen=$('listen').checked;
  const names={idle:'未连接',test:'本机麦克风测试',preparing:'准备音频',gathering:'收集网络地址',
    offer:'等待应答码',answer:'等待队友确认',connecting:'正在直连',live:'通话中',retry:'连接中断，重试中'};
  $('status').textContent=names[phase];
  $('status').dataset.state=live?'live':wait||setup?'wait':'idle';
  document.body.classList.toggle('connected',live);
  $('selfText').textContent=listen?'免麦模式':s?.muted?'麦克风已静音':s?.raw?(live||testing?'麦克风已开启':'麦克风已就绪'):'未启用麦克风';
  $('peerText').textContent=live?(s.deaf?'已关闭收听':s.peerState||'已连接'):'等待连接';
  $('mute').disabled=!live||listen;$('deaf').disabled=!live;$('tone').disabled=!live||!!s?.sendingTone;
  $('hang').disabled=idle;
  label('hang',idle||s?.started?'挂断':'取消');
  label('mute',s?.muted?'开麦':'静音');label('deaf',s?.deaf?'开声音':'关声音');
  $('mute').setAttribute('aria-pressed',String(!!s?.muted));
  $('deaf').setAttribute('aria-pressed',String(!!s?.deaf));
  $('host').setAttribute('aria-pressed',String(host));$('join').setAttribute('aria-pressed',String(!host));
  $('test').textContent=testing?'停止测试':'测试麦克风';
  $('test').disabled=!ready||listen||(!idle&&!testing);
  $('listen').disabled=!idle;
  for(const id of ['input',...effects])$(id).disabled=!idle||listen;
  $('output').disabled=!audio.setSinkId;
  $('server').textContent=$('stun').checked?server.replace(/^stun:/,''):'仅尝试本机可达地址';
  show('setup',idle);show('reset',!idle&&!live&&!testing);
  const getAnswer=phase==='offer';
  show('inbox',(idle&&!host)||getAnswer);show('outbox',getAnswer||phase==='answer');
  $('outLabel').textContent=getAnswer?'① 复制邀请码，私发给队友':'复制应答码，立即发回给队友';
  $('inLabel').textContent=getAnswer?'② 粘贴队友返回的应答码':'粘贴发起方的邀请码';
  $('peer').placeholder=getAnswer?'AVV1-A.…':'AVV1-I.…';
  $('own').value=s?.code||'';
  $('step').textContent=live?'通话详情':testing?'本机测试':wait?'连接队友':'建立通话';
  $('action').disabled=!ready||(!idle&&!getAnswer)||!!s?.busy;
  show('action',idle||getAnswer||setup);
  $('action').textContent=getAnswer?'确认应答并连接':setup?'正在准备…':host?'生成邀请码':'生成应答码';
  const text={
    idle:host?'生成邀请码后发给队友，收到应答码再确认连接。':'请队友先发起通话。生成应答码后，将它私发回去。',
    preparing:'请允许使用麦克风。没有音频设备时，可取消并勾选免麦模式。',
    test:'对着麦克风说话，观察左侧电平。测试期间不回放、不发送声音。',
    gathering:'正在收集可用的 UDP 地址，请稍候。',
    offer:'请在 3 分钟内完成交换。队友应选择「加入通话」。',
    answer:'等发起方粘贴应答码后即可自动接通。请在 60 秒内完成确认。',
    connecting:'正在建立加密的双人连接，请双方保持页面打开。',
    retry:'暂时失去连接，正在尝试恢复。若未恢复，请重新交换连接码。',
    live:'双方已通过 WebRTC 直连。请轮流说话，观察对方电平。点击「发测试音」会向队友发送三声短音，静音时也能主动发送。'
  };
  $('hint').textContent=text[phase]+(s?.noMapping&&wait?' 未获得 STUN 映射，跨网连接可能失败。':'');
  $('export').disabled=!report;
}
function newReport(){
  return {version:'AVV1',session:null,role,startedUTC:now(),mode:$('stun').checked?'auto':'host',
    listenOnly:$('listen').checked,state:'preparing',samples:[]};
}
function change(s,phase){
  if(s!==call)return;
  s.phase=phase;if(s.log)s.log.state=phase;
  render();
}
function finish(s,reason,msg=''){
  if(!s||s!==call)return;
  const wasLive=!!s.started;
  call=null;show('stalled',false);
  clearTimeout(s.timeout);clearInterval(s.timer);clearTimeout(s.toneTimer);
  if(s.log){
    s.log.state=reason;s.log.endedUTC=now();
    if(wasLive)s.log.durationSec=duration(s);
  }
  try{if(s.channel?.readyState==='open'&&reason==='local-end')s.channel.send('bye')}catch{}
  s.pc?.close();stop(s.raw);stop(s.out?.stream);s.ctx?.close().catch(()=>{});
  audio.pause();audio.srcObject=null;audio.muted=false;
  $('own').value=$('peer').value='';show('play',false);
  for(const id of ['self','other'])$(id).classList.remove('speaking');
  $('localMeter').value=$('peerMeter').value=0;
  if(!wasLive&&s.log)$('path').textContent='未建立直连';
  $('transport').textContent=wasLive?'通话结束':'WebRTC · 直连';
  render();notice(msg);
}
function abort(s,reason,msg){finish(s,reason,msg)}
function deadline(s,ms,reason,msg){
  clearTimeout(s.timeout);
  s.timeout=setTimeout(()=>abort(s,reason,msg),ms);
}
function localState(s){return !s.raw?'listen':s.muted?'muted':'mic'}
function syncMic(s){
  const open=!s.muted&&(s.phase==='test'||s.phase==='live');
  if(s.raw)s.raw.getAudioTracks()[0].enabled=open;
  s.micGain.gain.value=open?1:0;
  try{if(s.channel?.readyState==='open')s.channel.send(localState(s))}catch{}
}
async function devices(){
  try{
    const list=await navigator.mediaDevices.enumerateDevices();
    for(const [key,kind] of [['input','audioinput'],['output','audiooutput']]){
      const sel=$(key),last=sel.value;
      sel.replaceChildren(new Option('系统默认',''));
      for(const d of list.filter(d=>d.kind===kind&&d.deviceId&&d.deviceId!=='default')){
        sel.add(new Option(d.label||'设备 '+sel.length,d.deviceId));
      }
      if(Array.from(sel.options).some(o=>o.value===last))sel.value=last;
    }
  }catch{}
}
async function setupAudio(s){
  const ctx=s.ctx=new AudioContext({latencyHint:'interactive',sampleRate:48000});
  s.micGain=ctx.createGain();s.micGain.gain.value=0;
  s.localMeter=ctx.createAnalyser();s.localMeter.fftSize=1024;
  s.out=ctx.createMediaStreamDestination();s.out.channelCount=1;
  s.micGain.connect(s.localMeter);s.localMeter.connect(s.out);
  await ctx.resume();
  if(s!==call)return;
  if($('listen').checked){
    // Keep a silent audio track running without requesting a microphone.
    s.silence=ctx.createConstantSource();s.silence.offset.value=0;
    s.silence.connect(s.localMeter);s.silence.start();
    return;
  }
  const options={channelCount:1};
  if($('input').value)options.deviceId={exact:$('input').value};
  for(const id of effects)options[id]=$(id).checked;
  const raw=await navigator.mediaDevices.getUserMedia({audio:options,video:false});
  if(s!==call){stop(raw);return}
  s.raw=raw;
  const track=raw.getAudioTracks()[0];
  track.enabled=false;
  track.onended=()=>abort(s,'mic-ended','麦克风被移除，请重新选择设备。');
  const settings=track.getSettings();
  for(const id of effects)if(typeof settings[id]==='boolean')$(id).checked=settings[id];
  s.source=ctx.createMediaStreamSource(raw);s.source.connect(s.micGain);
  devices();
}
async function playback(s){
  if(!s||s!==call)return;
  try{
    await s.ctx.resume();
    if(s===call&&audio.srcObject)await audio.play();
    if(s===call)show('play',false);
  }catch{if(s===call)show('play',true)}
}
function sendTone(s){
  if(!s||s.phase!=='live'||s.sendingTone)return;
  s.sendingTone=true;$('tone').disabled=true;
  const ctx=s.ctx;
  for(let i=0;i<3;i++){
    const start=ctx.currentTime+.03+i*.31;
    const osc=ctx.createOscillator(),gain=ctx.createGain();
    osc.frequency.value=[523,659,784][i];
    gain.gain.setValueAtTime(0,start);
    gain.gain.linearRampToValueAtTime(.14,start+.018);
    gain.gain.linearRampToValueAtTime(0,start+.235);
    osc.connect(gain);gain.connect(s.localMeter);
    osc.start(start);osc.stop(start+.25);
    osc.onended=()=>{osc.disconnect();gain.disconnect()};
  }
  s.toneTimer=setTimeout(()=>{s.sendingTone=false;if(s===call)$('tone').disabled=s.phase!=='live'},1050);
}
const meterData=new Float32Array(1024);
function paintMeters(){
  if(call){
    for(const [name,person] of [['localMeter','self'],['peerMeter','other']]){
      const node=call[name];if(!node)continue;
      node.getFloatTimeDomainData(meterData);
      let sum=0;for(const n of meterData)sum+=n*n;
      const rms=Math.sqrt(sum/meterData.length);
      $(name).value=Math.min(1,Math.sqrt(rms)*2.5);
      $(person).classList.toggle('speaking',rms>.009);
    }
  }
}
setInterval(paintMeters,85);
function numbers(r){
  $('rtt').textContent=r?.rttMS!=null?r.rttMS+' ms':'—';
  $('jitter').textContent=r?.jitterMS!=null?r.jitterMS+' ms':'—';
  $('loss').textContent=r?.lossPct!=null?r.lossPct.toFixed(2)+'%':'—';
  $('packets').textContent=r?r.sent+' / '+r.received:'—';
  $('path').textContent=r?.path||'无需部署语音服务器';
  $('transport').textContent=r?.codec?r.codec+' · 直连':'WebRTC · 直连';
}
async function refresh(s){
  if(s!==call||!s.started||s.polling)return;
  s.polling=true;
  $('clock').textContent=time(duration(s));
  try{
    const r=await sample(s.pc,duration(s));
    if(s!==call)return;
    numbers(r);
    const previous=s.log.samples.at(-1);
    if(!previous||r.received>previous.received)s.lastRx=r.seconds;
    if(!previous||r.sent>previous.sent)s.lastTx=r.seconds;
    const stalled=r.seconds-s.lastRx>=5||r.seconds-s.lastTx>=5;
    show('stalled',stalled&&s.phase==='live');
    // Limit history to the latest hour. RTP counters remain cumulative.
    if(s.log.samples.length>=3600)s.log.samples.shift();
    s.log.samples.push(r);
  }catch{}finally{s.polling=false}
}
function readyToTalk(s){
  if(s!==call||s.pc.connectionState!=='connected'||s.channel?.readyState!=='open'||s.phase==='live')return;
  clearTimeout(s.timeout);
  if(!s.started){
    s.started=performance.now();s.log.connectedUTC=now();
    s.log.connectMS=Math.round(s.started-s.connecting);
    s.timer=setInterval(()=>refresh(s),1000);
  }
  s.code='';$('peer').value='';
  change(s,'live');syncMic(s);notice('');refresh(s);playback(s);
}
function bind(s,channel){
  if(s!==call||s.channel||channel.label!=='avv1'){channel.close();return}
  s.channel=channel;
  channel.onopen=()=>readyToTalk(s);
  channel.onmessage=({data})=>{
    if(s!==call)return;
    if(data==='bye'){finish(s,'remote-end','队友已挂断。');return}
    if(['mic','listen','muted'].includes(data)){
      s.peerState={mic:'麦克风已开启',listen:'免麦模式',muted:'对方已静音'}[data];
      render();
    }
  };
  channel.onclose=()=>finish(s,'channel-closed','队友已离开或控制通道已关闭。');
  if(channel.readyState==='open')readyToTalk(s);
}
function makePC(s){
  const pc=s.pc=new RTCPeerConnection({
    iceServers:$('stun').checked?[{urls:server}]:[],bundlePolicy:'max-bundle'
  });
  pc.onconnectionstatechange=()=>{
    if(s!==call)return;
    if(pc.connectionState==='failed'){
      abort(s,'ice-failed','UDP 直连失败。请重新交换新码，检查网络、UDP 和 STUN。');
    }else if(pc.connectionState==='disconnected'&&s.phase==='live'){
      change(s,'retry');syncMic(s);
      deadline(s,15000,'disconnected','无法恢复，请重新交换连接码。');
    }else readyToTalk(s);
  };
  pc.ontrack=e=>{
    if(s!==call||e.track.kind!=='audio')return;
    const stream=new MediaStream([e.track]);
    s.peerMeter=s.ctx.createAnalyser();s.peerMeter.fftSize=1024;
    s.remote=s.ctx.createMediaStreamSource(stream);s.remote.connect(s.peerMeter);
    audio.srcObject=stream;playback(s);
  };
  pc.ondatachannel=e=>bind(s,e.channel);
  // addTrack lets the answerer reuse the audio m-line from a remote offer.
  const sender=pc.addTrack(s.out.stream.getAudioTracks()[0],s.out.stream);
  const tr=pc.getTransceivers().find(t=>t.sender===sender);
  const opus=RTCRtpSender.getCapabilities('audio')?.codecs.filter(c=>c.mimeType.toLowerCase()==='audio/opus');
  if(opus?.length&&tr.setCodecPreferences)tr.setCodecPreferences(opus);
  return pc;
}
async function start(test=false){
  if(!ready||call||exited)return;
  const host=role==='host',s=call={phase:'preparing',muted:false,deaf:false,log:null};
  notice('');render();
  try{
    let offer;
    if(!test&&!host){
      try{offer=await decode($('peer').value,'offer')}
      catch(err){if(s===call){call=null;render();notice(err.message)}return}
      if(s!==call)return;
    }
    if(!test){
      s.log=report=newReport();
      s.id=offer?.id||crypto.randomUUID().replaceAll('-','').slice(0,24);
      s.log.session=s.id.slice(0,12);
      $('peer').value='';$('clock').textContent='00:00';numbers(null);
    }
    await setupAudio(s);
    if(s!==call)return;
    if(test){change(s,'test');syncMic(s);return}
    change(s,'gathering');
    const pc=makePC(s),type=host?'offer':'answer';
    if(host)bind(s,pc.createDataChannel('avv1'));
    else{
      s.log.remoteCandidates=candidates(offer.description.sdp);
      await pc.setRemoteDescription(offer.description);
    }
    if(s!==call)return;
    const startAt=performance.now();
    const sdp=await gather(pc,host?await pc.createOffer():await pc.createAnswer());
    if(s!==call)return;
    s.log.gatherMS=Math.round(performance.now()-startAt);
    s.log.localCandidates=candidates(sdp);
    s.noMapping=$('stun').checked&&!s.log.localCandidates.mapped;
    const code=await encode(type,sdp,s.id);
    if(s!==call)return;
    s.code=code;
    if(!host)s.connecting=performance.now();
    change(s,type);
    deadline(s,host?180000:60000,'expired','等待超时，请双方重新交换新码。');
  }catch(err){
    const message=s.phase==='preparing'?'无法打开音频设备。请检查麦克风权限，或勾选免麦模式后重试。':
      err.name==='Error'?err.message:'无法建立本次会话。请确认使用相同版本的 Edge 或 Chrome 及完整的新码。';
    abort(s,s.phase==='preparing'?'audio-error':'setup-error',message);
  }
}
async function answer(s){
  if(s.busy||s.phase!=='offer')return;
  s.busy=true;render();notice('');
  let response;
  try{response=await decode($('peer').value,'answer',s.id)}
  catch(err){if(s===call){s.busy=false;render();notice(err.message)}return}
  if(s!==call)return;
  s.log.remoteCandidates=candidates(response.description.sdp);
  s.connecting=performance.now();s.code='';$('peer').value='';
  change(s,'connecting');
  deadline(s,40000,'timeout','连接超时。请重新交换连接码或尝试其他网络。');
  try{await s.pc.setRemoteDescription(response.description)}
  catch{abort(s,'invalid-answer','无法应用应答码，请双方重新生成。')}
}
$('action').onclick=()=>call?answer(call):start();
for(const id of ['host','join'])$(id).onclick=()=>{role=id;$('peer').value='';notice('');render()};
$('copy').onclick=async()=>{
  try{
    await navigator.clipboard.writeText($('own').value);
    $('copy').textContent='已复制';setTimeout(()=>$('copy').textContent='复制',1600);
  }catch{$('own').select();notice('已选中连接码，请按 Ctrl+C 复制。')}
};
$('test').onclick=()=>call?finish(call,'test-end'):start(true);
$('listen').onchange=$('stun').onchange=render;
$('reset').onclick=$('hang').onclick=()=>finish(call,'local-end');
$('mute').onclick=()=>{if(call){call.muted=!call.muted;syncMic(call);render()}};
$('deaf').onclick=()=>{if(call){audio.muted=call.deaf=!call.deaf;render()}};
$('tone').onclick=()=>sendTone(call);
$('play').onclick=()=>playback(call);
$('volume').oninput=()=>{audio.volume=Number($('volume').value)/100;$('pct').textContent=$('volume').value+'%'};
$('volume').oninput();
$('output').onchange=async()=>{
  try{await audio.setSinkId($('output').value)}
  catch{$('output').value='';await audio.setSinkId('').catch(()=>{});notice('切换扬声器失败，请检查输出设备。')}
};
$('export').onclick=()=>{
  if(!report)return;
  const link=document.createElement('a');
  link.href=URL.createObjectURL(new Blob([JSON.stringify(report,null,2)],{type:'application/json'}));
  link.download='AstraVox-Voice-'+report.session+'-'+report.role+'-'+Date.now()+'.json';
  link.click();setTimeout(()=>URL.revokeObjectURL(link.href),5000);
};
$('exit').onclick=async()=>{
  exited=true;finish(call,'local-end');
  document.querySelector('main').textContent='通话已结束，可以关闭此页面。';
  $('exit').disabled=true;
  await api('exit').catch(()=>{});
};
window.addEventListener('pagehide',()=>finish(call,'local-end'));
navigator.mediaDevices?.addEventListener('devicechange',devices);
render();heartbeat();setInterval(heartbeat,20000);
