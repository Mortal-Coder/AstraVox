'use strict';
const $=id=>document.getElementById(id);
const key=location.hash.slice(1)||sessionStorage.configKey;
sessionStorage.configKey=key;history.replaceState(null,'',location.pathname);
const bus=busFor(key),p=readPrefs();
let pttKey='';
const chords=['muteKey','deafKey','modeKey'];
for(const id of chords){
 const select=$(id);select.add(new Option('禁用','-'));
 for(const mod of ['A','S'])for(const name of 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'){
   const value=mod+name;select.add(new Option(keyLabel(value),value));
 }
}
function tab(id){
 for(const b of document.querySelectorAll('nav button')){
  const active=id===b.dataset.pane;b.classList.toggle('active',active);
  $(b.dataset.pane).hidden=!active;
 }
}
for(const b of document.querySelectorAll('nav button'))b.onclick=()=>tab(b.dataset.pane);
tab('sound');
function status(msg,bad=false){$('saved').textContent=msg;$('saved').classList.toggle('bad',bad)}
function pct(v){return Math.max(0,Math.min(100,(v+70)/70*100))+'%'}
function paint(id){
 const el=$(id);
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
 if(m.type==='sync'){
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
