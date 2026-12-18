'use strict';
const $ = id => document.getElementById(id);
const icons = {
  gear:'<path d="M3 7h4m4 0h10M3 17h10m4 0h4"/><circle cx="9" cy="7" r="2.4"/><circle cx="15" cy="17" r="2.4"/>',
  quit:'<path d="M12 2v9M6 5a9 9 0 1 0 12 0"/>',
  tray:'<path d="M12 3v12m-5-5 5 5 5-5M3 15v5h18v-5"/>',
  mic:'<rect x="9" y="2" width="6" height="13" rx="3"/><path d="M5 10v2a7 7 0 0 0 14 0v-2M12 19v3M9 22h6"/>',
  phones:'<path d="M3 16v-4a9 9 0 0 1 18 0v4"/><rect x="3" y="12" width="5" height="9" rx="2"/><rect x="16" y="12" width="5" height="9" rx="2"/>',
  signal:'<path stroke-width="3" d="M4 20v-2m5 2v-6m5 6V9m5 11V4"/>',
  eye:'<path d="M2 12Q12-3 22 12Q12 27 2 12Z"/><circle cx="12" cy="12" r="3"/>',
  phone:'<path d="M5 3h3l2 5-2.5 2Q10 15 14 16.5l2-2.5 5 2v3q0 3-4 2Q6 18 3 7Q2 3 5 3Z"/>'
};
document.querySelectorAll('[data-i]').forEach(n=>n.innerHTML='<svg viewBox="0 0 24 24">'+icons[n.dataset.i]+'</svg>');
// Original headset mascots. No external assets or network fonts.
function cat(id,fur,shade,ear,bg,band){
  $(id).querySelector('.portrait').innerHTML=`<svg viewBox="0 0 128 128" aria-hidden="true">
  <circle cx="64" cy="64" r="64" fill="${bg}"/>
  <g fill="none" stroke="${band}" opacity=".58"><path d="M13 43l3 3m0-3-3 3m91-17 5 5m0-5-5 5M26 94v7m-4-4h8"/><circle cx="83" cy="15" r="1"/></g>
  <path d="M34 117Q36 89 64 88T94 117Q64 134 34 117" fill="${shade}"/>
  <path d="M46 121Q46 98 64 97T82 121Q64 128 46 121" fill="${fur}"/>
  <g stroke="#111c2d" stroke-linejoin="round" stroke-width="3">
  <path fill="${fur}" d="M26 59L28 24Q29 18 36 22L53 36Q64 33 75 36L93 22Q100 18 100 25L102 59Q114 98 64 101Q14 98 26 59Z"/>
  <path fill="${ear}" stroke="none" d="M35 47L35 30 49 40M93 47L93 30 79 40"/>
  <path fill="${shade}" stroke="none" d="M52 38l5 11 3-13h8l2 13 6-11Q64 34 52 38"/>
  <rect x="33" y="55" width="62" height="32" rx="15" fill="#1b2940"/>
  <path stroke="${band}" stroke-linecap="round" stroke-width="5" d="M51 67v7m26-7v7"/>
  <path stroke-width="2" stroke="${band}" fill="none" d="M60 74q4 5 8 0"/>
  <path d="M22 69C17 6 111 6 106 69" fill="none" stroke-width="9"/>
  <path d="M22 69C17 6 111 6 106 69" fill="none" stroke-width="4" stroke="${band}"/>
  <rect x="15" y="54" width="15" height="31" rx="7" fill="${band}"/><rect x="98" y="54" width="15" height="31" rx="7" fill="${band}"/>
  <path d="M105 82Q104 96 82 95" fill="none" stroke-width="4"/><rect x="74" y="91" width="12" height="7" rx="3" fill="${band}"/>
  </g></svg>`;
}
cat('me','#def9f2','#7acdbc','#ed9c98','#245c61','#6ff7ce');
cat('other','#ffdfab','#e09961','#dd836d','#574465','#ffc188');
cat('third','#f0e5ff','#b59ee0','#dc98b0','#494675','#c7abff');
cat('fourth','#d4efff','#78afdc','#ef999f','#254769','#89ceff');
cat('fifth','#ffe1ea','#e69ab2','#f0a58d','#5c3d58','#ffb6cf');
for(const h of [5,10,17,8,26,15,8,16,6]){
  const b=document.createElement('b'); b.style.height=h+'px'; $('wave').append(b);
}

const ticket = location.hash.slice(1) || sessionStorage.ticket;
if (ticket) sessionStorage.ticket=ticket;
history.replaceState(null,'','/');
const effects=['echoCancellation','noiseSuppression','autoGainControl'];
const settings=['gain','volume','name',...effects];
const outputs=[...document.querySelectorAll('audio[data-peer]')];
const audio=outputs[0];
const seats=[...document.querySelectorAll('.seat[data-slot]')].map(el=>({
  el,name:el.querySelector('strong'),state:el.querySelector('span')
}));
let capacity=2, peers=[];
const hasPeer=()=>peers.some(Boolean);
function selectCapacity(n){
  if(session||!roomMode(n))return;
  capacity=n;
  render();
}
for(const [id,n] of MODE_BUTTONS){
  $(id).onclick=()=>{
    if(session)return;
    cancelAuto();selectCapacity(n);
    hint(roomMode(n).hint);
  };
}
function setRoster(m){
  if(attempt)attempt.chatPeers=m.chatPeers||0;
  const next=[];
  if(capacity===2){
    if(m.name)next[0]={name:m.name,muted:!!m.muted};
  }else{
    for(const p of m.peers||[]){
      if(Number.isInteger(p.slot)&&p.slot>=0&&p.slot<capacity-1&&p.name)next[p.slot]=p;
    }
  }
  const joined=next.some((p,i)=>p.name!==peers[i]?.name);
  const left=peers.some((p,i)=>p.name!==next[i]?.name);
  if(joined||left){
    if(!signalLost)cue('notifyPeer',joined);
    if(hasPeer()!==next.some(Boolean))configureGate(true);
  }
  next.forEach((p,i)=>{
    const old=peers[i];
    if(old?.name===p.name){old.muted=!!p.muted;next[i]=old}
    else next[i]={name:p.name,muted:!!p.muted,level:100};
  });
  peers=next;render();
}
let ctrl, ready=false, muted=false, deaf=false, media=null, session=null, attempt=null;
let counter=0, started=0, testing=false, acquiring=false;
let pendingInput=0;
// PTT authorization lasts only while the native side renews it. A scheduled
// Web Audio cutoff also works when background JavaScript timers slow down.
let ptt=localStorage.talkMode==='ptt', held=false, watch='', revision=0, lease=0, expiry;
let trayAvailable=false, lastState='', hotkeyAvailable=false;
const binding=$('binding');
binding.value=localStorage.talkKey||'F8';
if(!binding.value)binding.value='F8';
$('minTray').checked=localStorage.minTray!=='false';
function canWatch(){
  return !roomChat.typing() && ready && ptt && !muted && !acquiring && (testing || (attempt?.live && hasPeer()));
}
function blocked(){return muted || (ptt && (!held || Date.now()>=lease || !canWatch()))}
function resetHold(){
  clearTimeout(expiry);held=false;lease=0;
}
function syncWatch(){
  const key=canWatch()?binding.value:'';
  if(watch===key)return;
  resetHold();watch=key;
  send(ctrl,{type:'watch',name:key,code:String(++revision)});
}
function pressEvent(m){
  if(!watch||!canWatch()||m.code!==String(revision))return;
  if(m.type==='up'){
    resetHold();render();return;
  }
  const age=Date.now()-Number(m.name);
  if(!Number.isFinite(age)||age< -50||age>300)return;
  const already=held;
  held=true;lease=Number(m.name)+520;
  clearTimeout(expiry);
  expiry=setTimeout(()=>{
    if(Date.now()>=lease){resetHold();render()}
  },Math.max(1,lease-Date.now()+5));
  if(already)updateVolumes();else render();
}
function setTalkMode(value){
  smart=value==='smart';ptt=value===true;
  localStorage.talkMode=smart?'smart':ptt?'ptt':'free';
  render();
}
$('free').onclick=()=>setTalkMode(false);
$('ptt').onclick=()=>setTalkMode(true);
binding.onchange=()=>{localStorage.talkKey=binding.value;
  if(prefs.duckKey===binding.value){prefs.duckKey='-';localStorage.prefs12=JSON.stringify(prefs);hint('与临时降音键重复，已停用临时降音，请在设置中重新选择',true)}
  render();sharePrefs()};
$('tray').onclick=()=>send(ctrl,{type:'hide'});
$('minTray').onchange=()=>{localStorage.minTray=$('minTray').checked;render()};
function desktopState(){
  const button=binding.selectedOptions[0].textContent;
  const active=!blocked();
  $('free').setAttribute('aria-pressed',!ptt&&!smart);
  $('smart').setAttribute('aria-pressed',smart);
  $('ptt').setAttribute('aria-pressed',ptt);
  binding.hidden=!ptt;
  $('talkState').textContent=muted?'已静音':ptt?(active?'正在发言':'按住发言'):smart?prefs.threshold+' dBFS':'开麦即说';
  $('talkState').classList.toggle('open',ptt && active);
  $('minTray').disabled=$('tray').disabled=!ready||!trayAvailable;
  if(!ready)return;
  const mode=muted?'麦克风已关闭':ptt?(active?'按键发言中':'按住 '+button+' 发言'):smart?'智能发言':'自由发言';
  const text=roomChat.trayPrefix()+(testing?'测试中':$('status').textContent)+'  ·  '+mode+(deaf?'  ·  耳机静音':'');
  const auto=trayAvailable&&$('minTray').checked;
  if(lastState!==text+auto+prefs.closeTray){
    send(ctrl,{type:'state',name:text,remember:auto,code:prefs.closeTray?'tray':'exit'});lastState=text+auto+prefs.closeTray;
  }
}
function syncMic(){
  syncWatch();syncDuck();updateVolumes();
  const a=attempt,closed=blocked();
  if(a?.sent&&a.closed!==closed){
    send(a.ws,{type:'mute',muted:closed});a.closed=closed;
  }
}

const errors={
 invalid:'邀请码格式有误，请复制 invite.txt 的完整一行',
 pin:'证书不匹配或已过期，请核对系统时间和最新邀请码',
 denied:'邀请码已失效，请向房主索取最新邀请码',
 full:'房间已满，请等待队友离开后再加入',
 room2:roomError(2),
 room4:roomError(4),
 room5:roomError(5),
 offer:'音频协商失败，请更新 Edge 或重新加入',
 network:'无法连接服务器，请检查服务是否已启动及 TCP 端口',
 udp:'语音链路未接通，请检查公网 IP 和 UDP 端口',
 lost:'服务器连接中断',mic:'无法使用麦克风，请检查设备及 Windows 和 Edge 的麦克风权限',
 device:'音频设备已断开，请重新选择麦克风',bridge:'本地程序已断开，请关闭窗口并重新启动',
 storage:'无法保存或删除邀请码，请检查本机目录权限'
};
function hint(text,error=false){$('message').textContent=text;$('message').className=error?'error':''}
function status(text,cls=''){$('status').textContent=text;document.body.className=cls}
function send(ws,data){if(ws?.readyState===1)ws.send(JSON.stringify(data))}
function socket(path){
  const ws=new WebSocket('ws://'+location.host+'/'+path);
  ws.addEventListener('open',()=>send(ws,{type:'auth',code:ticket}));
  return ws;
}
function controls(){
  ctrl=socket('control');
  ctrl.onmessage=e=>{
    const m=JSON.parse(e.data);
    if(m.type==='ready'){
      ready=true;status('语音未连接');
      document.title='星语 AstraVox '+clientVersion;
      trayAvailable=!!m.remember;

      if(!trayAvailable){$('minTray').checked=false;$('tray').title='系统托盘不可用'}
      if(m.invite){$('invite').value=m.invite;$('remember').checked=true}
      roomChat.selectRoom();readyFeatures(m);render();startUpdates();
    }else if(m.type==='keys'){missingKeys=m.code||'';keyStatus();sharePrefs()}
    else if(m.type==='overlayMoved')saveOverlayPosition(m.code);
    else if(m.type==='overlayError')hint('无法显示悬浮窗，请检查显示器设置后重试',true);
    else if(m.type==='overlay'){
      stopPreview();prefs.overlay=!prefs.overlay;localStorage.prefs12=JSON.stringify(prefs);
      sharePrefs();render();hint(prefs.overlay?'已开启游戏悬浮窗，通话时显示':'已关闭游戏悬浮窗');
    }
    else if(m.type==='openChat')$('chatTab').click();
    else if(m.type==='mode')setTalkMode(ptt?'smart':smart?false:true);
    else if(m.type==='duckdown'||m.type==='duckup')duckEvent(m);
    else if(m.type==='hidden'){if(testing){release();render();hint('已停止测试和耳返')}}
    else if(m.type==='toggle') toggleMute();
    else if(m.type==='storage')hint(errors.storage,true);
    else if(m.type==='up'||m.type==='down')pressEvent(m);
    else if(m.type==='deafen')$('deafen').click();
    else if(m.type==='leave')leave();
    else if(m.type==='exit'){leave();window.close()}
    else if(m.type==='trayError')hint('无法收起窗口，请检查系统托盘图标是否可用',true);
  };
  ctrl.onclose=()=>{stopPreview();ready=false;leave(errors.bridge)};
}
function render(){
  syncMic();desktopState();publishUpdate();roomChat.render();
  const live=!!attempt?.live;
  for(const id of ['input',...effects])$(id).disabled=acquiring||!!$(id).title;
  const multi=capacity>2;
  $('count').textContent=(live?1+peers.filter(Boolean).length:0)+' / '+capacity;
  for(const [id,n] of MODE_BUTTONS){
    $(id).disabled=!!session;
    $(id).setAttribute('aria-pressed',capacity===n);
  }
  const pair=document.querySelector('.pair');
  pair.classList.toggle('multi',multi);
  pair.classList.toggle('squad',capacity===4);
  pair.classList.toggle('five',capacity===5);
  seats.forEach(({el,name},i)=>{
    el.hidden=i>=capacity-1;
    const text=peers[i]?.name;
    name.textContent=text||(multi?'队友 '+(i+1):'队友');
    name.title=text||'';
    el.classList.toggle('vacant',!text);
  });
  $('myName').textContent=($('name').value.trim()||'玩家')+'（我）';
  $('mute').setAttribute('aria-pressed',muted);
  $('mute').querySelector('span').textContent=muted?'已静音':'麦克风';
  $('deafen').setAttribute('aria-pressed',deaf);
  $('deafen').querySelector('span').textContent=deaf?'已关闭':'耳机';
  $('join').classList.toggle('leave',!!session);
  $('join').querySelector('span').textContent=session?(live?'离开语音':'取消连接'):'加入语音';
  $('join').disabled=installing()||!ready||(!session&&acquiring);
  for(const id of ['name','invite','remember','eye'])$(id).disabled=!!session;
  $('test').disabled=installing()||!ready||!!session||acquiring;
  $('ear').hidden=!testing;$('ear').disabled=acquiring||deaf;
  $('test').textContent=testing?'结束测试':'测试麦克风';
  document.querySelector('.pair').classList.toggle('duet',hasPeer());
  paintSeats();showLevels(0);
}
function showLevels(a){
  const speaking=(smart?!!media?.gate?.open:a>.016)&&!blocked();
  $('me').classList.toggle('speaking',speaking);
  seats.forEach(({el,state},i)=>{
    if(el.hidden)return;
    const p=peers[i];
    const speaking=!!p&&!p.muted&&level(attempt?.tracks[i]?.meter)>.012;
    el.classList.toggle('speaking',speaking);
    state.textContent=!p?'等待加入':p.muted?'已静音':speaking?'正在说话':'已入座';
  });
  $('myState').textContent=muted?'麦克风已关闭':watch&&!held?'等待按键':testing?'测试中':!attempt?.live?'未入座':speaking?'正在说话':'已入座';
  drawOverlay();
  $('level').style.width=Math.min(100,Math.sqrt(a)*155)+'%';
}
function updateVolumes(){
  for (const id of ['gain','volume']){
    const el=$(id);
    $(id+'Value').textContent=el.value+'%';
    el.style.setProperty('--fill',el.value/(el.max||100)*100+'%');
  }
  const master=$('volume').value/100*(duck?prefs.duckLevel/100:1);
  outputs.forEach((el,i)=>{
    el.volume=master*((peers[i]?.level??100)/100);
    el.muted=deaf||!!peers[i]?.quiet;
  });
  $('volumeValue').textContent=Math.round(master*100)+'%';
  $('deafen').querySelector('span').textContent=deaf?'已关闭':duck?'降音中':'耳机';
  $('deafen').classList.toggle('duck',duck&&!deaf);
  configureGate();
  if(media){
    const stop=blocked(),param=media.gain.gain,t=media.ctx.currentTime;
    param.cancelScheduledValues(t);
    param.setValueAtTime(stop?0:$('gain').value/100,t);
    if(ptt&&!stop)param.setValueAtTime(0,t+Math.max(0,(lease-Date.now())/1000));
    if(media.raw)media.raw.getAudioTracks()[0].enabled=!stop;
    media.out.stream.getAudioTracks()[0].enabled=!stop && hasPeer() && !!attempt?.live;
  }
}
function toggleMute(){
  muted=!muted;render();cue("notifyMute",!muted);
}
for(const id of settings){
  const el=$(id), saved=localStorage.getItem(id);
  if(saved!=null){if(el.type==='checkbox')el.checked=saved==='true';else el.value=saved}
  el.addEventListener('input',()=>{
    localStorage.setItem(id,el.type==='checkbox'?el.checked:el.value);
    if(id==='name')render();else updateVolumes();
  });
}
$('mute').onclick=toggleMute;
$('deafen').onclick=()=>{deaf=!deaf;if(deaf)monitor(false);render()};
$('eye').onclick=()=>{
  const hide=$('invite').type==='text';
  $('invite').type=hide?'password':'text';
  $('eye').title=hide?'显示邀请码':'隐藏邀请码';
  $('eye').setAttribute('aria-label',$('eye').title);
};
$('remember').onchange=()=>{if(!$('remember').checked){cancelAuto();send(ctrl,{type:'forget'});prefs.automatic=false;localStorage.prefs12=JSON.stringify(prefs);sharePrefs()}};

async function devices(){
  const list=await navigator.mediaDevices.enumerateDevices();
  for(const id of ['input','output']){
    const el=$(id),val=el.value||localStorage.getItem(id);
    el.length=1;
    list.filter(d=>d.kind==='audio'+id&&d.deviceId&&!['default','communications'].includes(d.deviceId)).forEach((d,i)=>{
      el.add(new Option(d.label||'设备 '+(i+1),d.deviceId));
    });
    if([...el.options].some(o=>o.value===val))el.value=val;
  }
}
async function sink(){
  if(!audio.setSinkId)return;
  try{await Promise.all(outputs.map(el=>el.setSinkId($('output').value)));localStorage.setItem('output',$('output').value)}
  catch{$('output').value='';localStorage.removeItem('output');await Promise.allSettled(outputs.map(el=>el.setSinkId('')));hint('所选输出设备不可用，已切换到系统默认设备',true)}
}
$('output').onchange=()=>{monitor(false);sink()};
$('output').disabled=!audio.setSinkId;
function stopStream(stream){stream?.getTracks().forEach(t=>t.stop())}
async function capture(m){
  const order=++pendingInput, options={channelCount:1};
  if($('input').value)options.deviceId={exact:$('input').value};
  for(const id of effects)options[id]=$(id).checked;
  // Chromium can reuse an active capture pipeline with its previous processing flags.
  // Keep the WebRTC sender alive, but close the old microphone before reacquiring it.
  if(m.raw){m.source.disconnect();stopStream(m.raw);m.raw=null;m.source=null}
  const raw=await navigator.mediaDevices.getUserMedia({audio:options,video:false});
  if(media!==m||pendingInput!==order){stopStream(raw);return}
  const track=raw.getAudioTracks()[0];track.enabled=!blocked();
  track.onended=()=>{if(media===m&&m.raw===raw)leave(errors.device)};

  m.raw=raw;m.source=m.ctx.createMediaStreamSource(raw);m.source.connect(m.gain);
  const actual=track.getSettings();
  for(const id of effects){
    if(typeof actual[id]==='boolean'){
      $(id).checked=actual[id];localStorage.setItem(id,actual[id]);
    }else{$(id).disabled=true;$(id).title='当前设备未报告此功能'}
  }
  if(options.deviceId)localStorage.setItem('input',actual.deviceId||'');
  await devices();
  if(media===m&&!options.deviceId&&$('input').value&&order===pendingInput){
    return capture(m);
  }
  if(media===m)await sink();
}
for(const id of ['input',...effects]){
  $(id).onchange=async()=>{
    if(id==='input')localStorage.setItem('input',$(id).value);
    if(!media||acquiring)return;
    const m=media;
    acquiring=true;render();
    try{await capture(m);if(m===media)updateVolumes()}catch{if(m===media)leave(errors.mic)}
    finally{if(m===media){acquiring=false;render()}}
  };
}
async function openMic(){
  acquiring=true;render();
  const ctx=new AudioContext({latencyHint:'interactive',sampleRate:48000});
  const m=media={ctx,gain:ctx.createGain(),meter:ctx.createAnalyser(),out:ctx.createMediaStreamDestination()};
  m.out.channelCount=1;m.meter.fftSize=2048;
  m.out.stream.getAudioTracks()[0].enabled=false;
  await ctx.resume();await ctx.audioWorklet.addModule('gate.js');
  if(media!==m)return false;
  m.processor=new AudioWorkletNode(ctx,'speech-gate',{channelCount:1,channelCountMode:'explicit',outputChannelCount:[1]});
  m.processor.port.onmessage=e=>gateStatus(m,e.data);
  m.processor.onprocessorerror=()=>{if(media===m)leave('声音处理失败，请重新加入')};
  m.gain.connect(m.meter);m.gain.connect(m.processor);m.processor.connect(m.out);
  if(testing){m.monitor=ctx.createMediaStreamDestination();m.processor.connect(m.monitor)}
  configureGate(true);
  m.gain.gain.value=blocked()?0:$('gain').value/100;
  await capture(m);
  if(media!==m)return false;
  acquiring=false;updateVolumes();render();return true;
}
function release(){
  monitor(false);bus.postMessage({type:'level',db:null});
  if(media?.monitor)stopStream(media.monitor.stream);
  if(media){
    stopStream(media.raw);stopStream(media.out.stream);
    media.ctx.close().catch(()=>{});media=null;
  }
  acquiring=false;testing=false;
}
$('test').onclick=async()=>{
  cancelAuto();
  if(testing){release();render();hint('麦克风测试已结束');return}
  testing=true;hint('对着麦克风说话，观察绿色电平条。测试声音仅在本机处理。');
  try{await openMic()}catch{leave(errors.mic)}
};
const samples=new Float32Array(2048);
function level(node){
  if(!node)return 0;
  node.getFloatTimeDomainData(samples);let sum=0;
  for(const s of samples)sum+=s*s;
  return Math.sqrt(sum/samples.length);
}
setInterval(()=>{
  if(held&&Date.now()>=lease){resetHold();render()}
  if(media && (!document.hidden||prefs.overlay))showLevels(level(media.meter));
},95);

function clearCall(){
  const old=attempt;attempt=null;roomChat.voiceEnded();
  if(old){
    clearTimeout(old.timeout);clearTimeout(old.drop);
    old.pc.close();old.ws.close();old.tracks.forEach(t=>t.src.disconnect());
  }
  for(const el of outputs)el.srcObject=null;
  resetSpeaker();peers=[];syncMic();
  $('rtt').textContent='-- ms';$('loss').textContent='丢包 --';
}
function leave(reason=''){
  stopPreview();signalLost=false;
  clearTimeout(session?.timer);session=null;clearCall();release();started=0;
  $('clock').textContent='00:00';status('语音未连接');render();
  hint(reason||'已离开语音，麦克风采集已停止',!!reason);
}
function retry(a,code){
  if(attempt!==a)return;
  lost();clearCall();
  if(['invalid','pin','denied','offer','room2','room4','room5'].includes(code)||(code==='full'&&!started)||++counter>4){
    const mode=roomMode(capacity),incompatible=code==='offer'&&capacity>2;
    leave(incompatible?mode.label+'协商失败，请确认服务端已升级到 '+mode.minServer+' 或以上。':errors[code]||errors.network);
    return;
  }
  status('重新连接中','pending');render();
  hint((errors[code]||errors.lost)+'，正在重试（'+counter+'/4）',true);
  session.timer=setTimeout(connect,Math.min(8,2**(counter-1))*1000);
}
async function connect(){
  if(!session||!media)return;
  roomChat.selectRoom();
  const pc=new RTCPeerConnection({iceServers:[]});
  const ws=socket('call');
  const a=attempt={pc,ws,live:false,sent:false,tracks:[]};
  a.timeout=setTimeout(()=>retry(a,a.answered?'udp':'network'),15000);
  ws.onclose=()=>retry(a,'lost');
  ws.onmessage=async e=>{
    if(attempt!==a)return;
    const m=JSON.parse(e.data);
    if(m.type==='error'){retry(a,m.code);return}
    if(m.type==='storage')hint(errors.storage,true);
    if(m.type==='peer')setRoster(m);
    if(m.type==='chat'||m.type==='chatError')roomChat.receive(m);
    if(m.type==='avatar'){
      const p=peers[m.slot??0];
      if(p&&p.name===m.name){p.avatar=m.avatar||'';paintSeats()}
    }
    if(m.type==='answer'){
      a.separate=!!m.separate;a.chat=m.chat===true&&!a.separate;
      a.profiles=!!m.profiles;publishAvatar();
      a.answered=true;
      try{await pc.setRemoteDescription({type:'answer',sdp:m.sdp})}
      catch{retry(a,'offer')}
    }
  };
  pc.ontrack=e=>{
    if(attempt!==a)return;
    const id=e.streams[0]?.id||'';
    const match=/^duo(\d+)$/.exec(id);
    const slot=match?Number(match[1]):pc.getTransceivers().indexOf(e.transceiver);
    if(slot<0||slot>=capacity-1)return;
    const el=outputs[slot],stream=new MediaStream([e.track]);
    el.srcObject=stream;
    a.tracks[slot]?.src.disconnect();
    const src=media.ctx.createMediaStreamSource(stream);
    const meter=media.ctx.createAnalyser();meter.fftSize=2048;
    src.connect(meter);a.tracks[slot]={src,meter};
    el.play().catch(()=>{if(attempt===a)hint('点击窗口恢复队友声音',true)});
  };
  pc.onconnectionstatechange=()=>{
    if(attempt!==a)return;
    const state=pc.connectionState;
    if(state==='connected'){
      clearTimeout(a.timeout);clearTimeout(a.drop);counter=0;a.live=true;
      if(!started)started=Date.now();
      if(signalLost){signalLost=false;cue('notifyNet',true)}
      if(session.info.remember)localStorage.lastCapacity=String(capacity);
      status('语音已连接','live');render();
      hint('Opus  ·  '+roomMode(capacity).bitrate/1000+' kbps 目标码率  ·  服务器中转  ·  链路加密');
    }else if(state==='failed')retry(a,'udp');
    else if(state==='disconnected'){
      lost();a.live=false;status('网络波动','pending');render();clearTimeout(a.drop);a.drop=setTimeout(()=>retry(a,'udp'),4000);
    }
  };
  ws.onopen=async()=>{
    if(attempt!==a)return;
    try{
      const stream=media.out.stream;
      const sender=pc.addTrack(stream.getAudioTracks()[0],stream);
      // Reserve one receiving transceiver per remote seat before the first offer.
      for(let i=1;i<capacity-1;i++)pc.addTransceiver('audio',{direction:'recvonly'});
      const params=sender.getParameters();
      if(params.encodings.length){
        params.encodings[0].maxBitrate=roomMode(capacity).bitrate;
        await sender.setParameters(params);
      }
      const offer=await pc.createOffer();
      await pc.setLocalDescription(offer);
      if(attempt!==a)return;
      // ICE Lite server responds to client checks. No client candidates need signaling.
      a.closed=blocked();send(ws,{type:'offer',separate:true,chat:true,profiles:true,sdp:offer.sdp,muted:a.closed,...session.info});a.sent=true;
    }catch{retry(a,'offer')}
  };
}
$('join').onclick=async()=>{
  cancelAuto();
  if(session){leave();return}
  const name=$('name').value.trim(),invite=$('invite').value.trim();
  if(!name){hint('请填写昵称',true);return}
  if(!/^duo1\/[\d.]+:\d+\/[\w-]{43}\/[\w-]{43}$/.test(invite)){hint(errors.invalid,true);return}
  if(testing)release();
  $('invite').type='password';$('eye').title='显示邀请码';$('eye').setAttribute('aria-label','显示邀请码');
  const current=session={info:{name,invite,capacity,remember:$('remember').checked}};
  counter=0;status('连接中','pending');hint('正在检查麦克风和服务器连接…');render();
  try{if(await openMic()&&session===current)await connect()}
  catch{if(session===current)leave(errors.mic)}
};
setInterval(async()=>{
  if(started){
    const t=Math.floor((Date.now()-started)/1000);
    $('clock').textContent=[Math.floor(t/60),t%60].map(x=>String(x).padStart(2,'0')).join(':');
  }
  const a=attempt;if(!a?.live)return;
  const stats=await a.pc.getStats().catch(()=>null);
  if(!stats||attempt!==a)return;
  let lost=0,received=0;
  for(const r of stats.values()){
    if(r.type==='candidate-pair'&&r.state==='succeeded'&&r.currentRoundTripTime!=null)$('rtt').textContent=Math.round(r.currentRoundTripTime*1000)+' ms';
    if(r.type==='inbound-rtp'&&r.kind==='audio'){
      lost+=Math.max(0,r.packetsLost||0);
      received+=r.packetsReceived||0;
    }
  }
  $('loss').textContent=lost+received?'丢包 '+(lost*100/(received+lost)).toFixed(1)+'%':'丢包 --';
},1000);
document.addEventListener('pointerdown',()=>{for(const el of outputs)if(el.paused&&el.srcObject)el.play().catch(()=>{})});
window.addEventListener('pagehide',()=>{roomChat.shutdown();leave();ctrl?.close()});
navigator.mediaDevices.ondevicechange=()=>{monitor(false);devices().then(sink).catch(()=>{})};
$('cancelAuto').onclick=cancelAuto;
roomChat.init();initGame();featureControls();devices().catch(()=>{});render();updateVolumes();controls();
