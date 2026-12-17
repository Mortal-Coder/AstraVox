// Local settings are shared by the two WebView2 windows. No room secret is
// placed in BroadcastChannel messages or preferences.
let prefs=readPrefs(),nativeShell=false,smart=localStorage.talkMode==='smart';
let ear=false,duck=false,duckWatch='',duckRev=0,duckTimeout,missingKeys='',chimes=null;
let settingsWin,signalLost=false,autoTimer;
const bus=busFor(location.hash.slice(1)||sessionStorage.ticket);
function sharePrefs(warn=''){
  bus.postMessage({type:'sync',p:prefs,ptt:binding.value,
    keys:[...binding.options].map(o=>[o.value,o.text]),fail:missingKeys,warn});
}
function bindKeys(){
  send(ctrl,{type:'keys',code:[prefs.muteKey,prefs.deafKey,prefs.modeKey,prefs.overlayKey].join(',')});
}
function syncDuck(){
  const key=attempt?.live&&hasPeer()&&prefs.duckKey!=='-'&&prefs.duckKey!==binding.value?prefs.duckKey:'';
  if(duckWatch===key)return;
  clearTimeout(duckTimeout);duck=false;duckWatch=key;
  send(ctrl,{type:'duck',name:key,code:String(++duckRev)});
}
function duckEvent(m){
  if(!duckWatch||String(duckRev)!==m.code)return;
  const age=Date.now()-Number(m.name);
  if(m.type==='duckdown'&&(!Number.isFinite(age)||age>300))return;
  clearTimeout(duckTimeout);duck=m.type==='duckdown';
  if(duck)duckTimeout=setTimeout(()=>{duck=false;updateVolumes()},600);
  updateVolumes();
}
function configureGate(reset=false){
  if(!media?.processor)return;
  const config={smart,db:prefs.threshold,hold:prefs.hold,limit:prefs.limit,active:!blocked()};
  const key=JSON.stringify(config);
  if(media.config!==key||reset){
    media.config=key;
    media.processor.port.postMessage({...config,reset:reset||!config.active||!media.active});
    media.active=config.active;
  }
}
function gateStatus(m,data){
  if(media!==m)return;
  m.gate=data;bus.postMessage({type:'level',db:data.db});
  if(smart&&!blocked()) {
    $('talkState').textContent=data.open?'正在发言':'等待声音';
    $('talkState').classList.toggle('open',data.open);
  }
}
async function monitor(enable){
  const el=$('earAudio');ear=false;el.pause();el.srcObject=null;
  $('ear').textContent='开启耳返';$('ear').setAttribute('aria-pressed','false');
  if(!enable||!testing||!media?.monitor||deaf)return;
  const m=media;
  try{
    if(el.setSinkId)await el.setSinkId($('output').value);
    if(!testing||m!==media||deaf)return;
    el.volume=prefs.earLevel/100;
    el.srcObject=m.monitor.stream;
    await el.play();
    if(!testing||media!==m)return;
    ear=true;$('ear').textContent='关闭耳返';$('ear').setAttribute('aria-pressed','true');
    hint('耳返仅在本机播放。请佩戴耳机，避免外放啸叫。');
  }catch{el.srcObject=null;hint('耳返启动失败，请重新选择耳机',true)}
}
async function cue(kind,up){
  if(deaf||prefs.signalLevel===0||(kind&&!prefs[kind]))return;
  try{
    if(!chimes||chimes.state==='closed')chimes=new AudioContext();
    if(chimes.setSinkId&&chimes.sinkId!==$('output').value)await chimes.setSinkId($('output').value);
    await chimes.resume();
    const start=chimes.currentTime;
    const scale=kind==='notifyNet'?[392,494,659]:kind==='notifyPeer'?[523,784]:[660,880];
    if(!up)scale.reverse();
    scale.forEach((freq,i)=>{
      const o=chimes.createOscillator(),g=chimes.createGain(),t=start+.095*i;
      o.frequency.value=freq;
      g.gain.setValueAtTime(0,t);g.gain.linearRampToValueAtTime(.15*prefs.signalLevel/100,t+.008);
      g.gain.exponentialRampToValueAtTime(.0001,t+.125);
      o.connect(g);g.connect(chimes.destination);o.start(t);o.stop(t+.13);
    });
  }catch{hint('提示音播放失败，请检查输出设备',true)}
}
function lost(){
  if(started&&!signalLost){signalLost=true;cue('notifyNet',false)}
}
function keyStatus(){
  $('shortcut').textContent=missingKeys?'快捷键冲突 · '+missingKeys:prefs.muteKey==='-'?'全局静音未绑定':'全局静音 ';
  if(!missingKeys&&prefs.muteKey!=='-'){
    const k=document.createElement('kbd');k.textContent=keyLabel(prefs.muteKey);$('shortcut').append(k);
  }
}
function featureControls(){
  $('gear').onclick=()=>{
    if(update.version)bus.postMessage({type:'showUpdates'});
    if(nativeShell)send(ctrl,{type:'settings'});
    else {settingsWin=window.open('settings.html#'+ticket,'duo-prefs','popup,width=690,height=590');settingsWin?.focus()}
  };
  $('quit').onclick=()=>{leave();if(nativeShell)send(ctrl,{type:'exit'});else window.close()};
  $('smart').onclick=()=>setTalkMode('smart');
  $('ear').onclick=()=>monitor(!ear);
  bus.onmessage=({data:m})=>{
    if(m.type==='sync'){sharePrefs();publishUpdate(true)}
    if(m.type==='checkUpdate')checkUpdate();
    if(m.type==='installUpdate')installClient();
    if(m.type==='previewOverlay')previewOverlay();
    if(m.type==='preview')cue('',true);
    if(m.type==='close'||m.type==='endPreview'){
      if(previewTimer){stopPreview();drawOverlay()}
      if(m.type==='close')send(ctrl,{type:'settings',code:'close'});
    }
    if(m.type==='prefs'){
      const old=prefs;prefs=readPrefs();
      if(!prefs.automatic&&autoTimer)cancelAuto();
      if(old.muteKey!==prefs.muteKey||old.deafKey!==prefs.deafKey||old.modeKey!==prefs.modeKey||old.overlayKey!==prefs.overlayKey)bindKeys();
      if(old.overlay&&!prefs.overlay)stopPreview();
      if(ear)$('earAudio').volume=prefs.earLevel/100;
      render();
      if(prefs.automatic&&!$('remember').checked)sharePrefs('请在主窗口勾选记住邀请码，并成功加入一次');
    }
  };
}
function readyFeatures(m){
  if(prefs.duckKey===binding.value){
    prefs.duckKey='-';localStorage.prefs12=JSON.stringify(prefs);
  }
  nativeShell=m.code==='native';bindKeys();
  if(m.invite&&prefs.automatic&&!sessionStorage.autoAttempted){
    sessionStorage.autoAttempted='1';
    selectCapacity(savedCapacity(localStorage.lastCapacity));
    hint('3 秒后自动加入'+capacity+'人房，点击右侧取消');
    $('cancelAuto').hidden=false;
    autoTimer=setTimeout(()=>{
      autoTimer=null;$('cancelAuto').hidden=true;
      if(!session&&!testing&&ready&&prefs.automatic&&$('invite').value===m.invite)$('join').click();
    },3000);
  }
}
function cancelAuto(){
  if(!autoTimer)return;
  clearTimeout(autoTimer);autoTimer=null;$('cancelAuto').hidden=true;
  publishUpdate();
  hint('已取消本次自动加入');
}
