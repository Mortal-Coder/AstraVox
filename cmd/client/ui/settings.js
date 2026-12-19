'use strict';
const $=id=>document.getElementById(id);
const key=location.hash.slice(1)||sessionStorage.configKey;
sessionStorage.configKey=key;history.replaceState(null,'',location.pathname);
const bus=busFor(key),p=readPrefs();
let pttKey='';
const chords=['muteKey','deafKey','modeKey','overlayKey'];
for(const id of chords){
 const select=$(id);select.add(new Option('禁用','-'));
 for(const mod of ['A','S'])for(const name of 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'){
   const value=mod+name;select.add(new Option(keyLabel(value),value));
 }
}
function tab(id){
 if(id!=='game')bus.postMessage({type:'endPreview'});
 for(const b of document.querySelectorAll('nav button')){
  const active=id===b.dataset.pane;b.classList.toggle('active',active);
  $(b.dataset.pane).hidden=!active;
 }
}
for(const b of document.querySelectorAll('nav button'))b.onclick=()=>tab(b.dataset.pane);
tab('sound');
$('current').textContent='v'+clientVersion;
$('version').textContent='AstraVox '+clientVersion;
function updateInfo(){
 $('modeInfo').textContent={
  check:'发现新版本时，主窗口的「设置」会显示「有更新」。由你选择升级时间。',
  auto:'启动后若发现新版，会自动下载并重启。自动入房、通话或测试麦克风时仅提醒。',
  manual:'启动时不访问更新源。可随时点击「检查更新」。'
 }[p.updateMode];
}
$('check').onclick=()=>bus.postMessage({type:'checkUpdate'});
$('upgrade').onclick=()=>bus.postMessage({type:'installUpdate'});
function paintUpdate(m){
 const label={checking:'检查中',preparing:'准备中',downloading:'正在下载',verifying:'校验中',installing:'正在安装'}[m.phase];
 const pending=!!label;
 $('transfer').hidden=!pending||m.phase==='checking';
 const known=Number.isSafeInteger(m.total)&&m.total>0;
 if(m.phase==='downloading'){
   if(known){
     $('downloadBar').value=m.percent;
     $('downloadSize').textContent=(m.received/1048576).toFixed(2)+' / '+(m.total/1048576).toFixed(2)+' MiB';
     $('downloadPercent').textContent=m.percent+'%';
   }else{
     $('downloadBar').removeAttribute('value');
     $('downloadSize').textContent=formatBytes(m.received);
     $('downloadPercent').textContent='';
   }
   $('downloadSpeed').textContent=m.speedKnown?formatRate(m.speed):'';
 }else if(known){
   $('downloadBar').value=m.percent;
   $('downloadSize').textContent=(m.received/1048576).toFixed(2)+' / '+(m.total/1048576).toFixed(2)+' MiB';
   $('downloadPercent').textContent=m.percent+'%';
   $('downloadSpeed').textContent='';
 }else{
   $('downloadBar').removeAttribute('value');
   $('downloadSize').textContent='';
   $('downloadPercent').textContent='';
   $('downloadSpeed').textContent='';
 }
 const blocked=m.busy&&m.version&&!pending;
 $('updateTab').classList.toggle('hasUpdate',!!m.version);
 $('upgrade').hidden=!m.version;
 $('upgrade').disabled=pending||m.busy;
 $('upgrade').textContent=label?label+'…':'更新并重启';
 $('check').disabled=pending;
 $('check').textContent=m.phase==='checking'?'检查中…':'检查更新';
 const text=blocked?'发现 v'+m.version+'。语音、文件传输或测试进行中，请空闲后升级。':m.message;
 if($('updateStatus').textContent!==text)$('updateStatus').textContent=text;
 $('updateStatus').classList.toggle('bad',m.phase==='error');
 $('updateStatus').classList.toggle('available',!!m.version&&!blocked&&m.phase==='available');
 if(m.open)tab('updates');
}
function status(msg,bad=false){$('saved').textContent=msg;$('saved').classList.toggle('bad',bad)}
function pct(v){return Math.max(0,Math.min(100,(v+70)/70*100))+'%'}
function paint(id){
 const el=$(id);
 if(id==='updateMode')updateInfo();
 if(id==='overlayMode'){
   for(const b of document.querySelectorAll('[data-style]'))b.setAttribute('aria-pressed',b.dataset.style===p.overlayMode);
   $('layoutChoice').hidden=p.overlayMode==='compact';
 }
 if(id==='corner')$('customPosition').disabled=!localStorage.overlayPosition;
 if(el.type==='checkbox')el.checked=p[id];else el.value=p[id];
 if(el.type==='range'){
  document.querySelector('output[for="'+id+'"]').textContent=el.value+el.dataset.unit;
  el.style.setProperty('--fill',100*(+el.value-el.min)/(el.max-el.min)+'%');
 }
 $('mark').style.left=pct(p.threshold);
}
for(const id in p){
 const el=$(id);paint(id);
 el.oninput=()=>{
   const v=el.type==='range'?+el.value:el.type==='checkbox'?el.checked:el.value;
   if(chords.includes(id)&&v!=='-'&&chords.some(other=>other!==id&&p[other]===v)){
     paint(id);status('该组合键已用于其他操作',true);return;
   }
   if(id==='duckKey'&&v===pttKey){paint(id);status('请避开发言键',true);return}
   p[id]=v;paint(id);localStorage.prefs12=JSON.stringify(p);
   bus.postMessage({type:'prefs',p});status('已保存');
 };
}
bus.onmessage=({data:m})=>{
 if(m.type==='previewStatus')$('previewOverlay').textContent=m.active?'结束预览':'预览并拖动';
 else if(m.type==='update')paintUpdate(m);
 else if(m.type==='showUpdates')tab('updates');
 else if(m.type==='sync'){
  pttKey=m.ptt;
  $('duckKey').replaceChildren(new Option('禁用','-'),...m.keys.map(([v,t])=>new Option(t,v)));
  Object.assign(p,m.p);for(const id in p)paint(id);
  $('conflict').textContent=m.fail?'系统已占用以下快捷键，请更换 '+m.fail:'';
  if(m.warn)status(m.warn,true);
 }else if(m.type==='level'){
  $('db').textContent=m.db==null?'未采集':Math.round(m.db)+' dBFS';
  $('power').style.width=pct(m.db??-100);
 }
};
bus.postMessage({type:'sync'});
$('play').onclick=()=>bus.postMessage({type:'preview'});
$('done').onclick=()=>{bus.postMessage({type:'close'});if(!window.chrome?.webview)window.close()};
document.onkeydown=e=>{if(e.key==='Escape')$('done').click()};

for(const b of document.querySelectorAll('[data-style]'))b.onclick=()=>{
 $('overlayMode').value=b.dataset.style;
 $('overlayMode').oninput();
};
$('previewOverlay').onclick=()=>bus.postMessage({type:'previewOverlay'});
