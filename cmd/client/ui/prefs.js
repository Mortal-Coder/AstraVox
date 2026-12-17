'use strict';
const defaults={
 overlay:false,overlayMode:'full',overlayKey:'AO',corner:'tr',onlySpeaking:false,horizontal:false,opacity:90,scale:100,
 threshold:-40,hold:350,limit:true,earLevel:16,duckKey:'Mouse5',duckLevel:10,
 muteKey:'AM',deafKey:'AL',modeKey:'AP',signalLevel:25,notifyMute:true,
 notifyPeer:true,notifyNet:true,closeTray:true,automatic:false,updateMode:'check'
};
function readPrefs(){
  let data={};
  try{data=JSON.parse(localStorage.prefs12||'{}')||{}}catch{}
  const p={...defaults};
  for(const k in p)if(typeof data[k]===typeof p[k])p[k]=data[k];
  return p;
}
function keyLabel(v){
  if(!v||v==='-')return '禁用';
  return 'Ctrl + '+(v[0]==='A'?'Alt':'Shift')+' + '+v[1];
}
function busFor(id){return new BroadcastChannel('duo12-'+id)}
function formatBytes(bytes){
  bytes=Math.max(0,Number(bytes)||0);
  if(bytes<1024)return Math.round(bytes)+' B';
  if(bytes<1048576)return (bytes/1024).toFixed(bytes<10240?1:0)+' KiB';
  return (bytes/1048576).toFixed(bytes<10485760?2:1)+' MiB';
}
function formatRate(bytes){
  if(!Number.isFinite(bytes)||bytes<0)return '';
  const units=['B/s','KiB/s','MiB/s','GiB/s'];
  let value=bytes,i=0;
  while(value>=1024&&i<units.length-1){value/=1024;i++}
  const digits=i===0?0:value<10?2:value<100?1:0;
  return value.toFixed(digits)+' '+units[i];
}
