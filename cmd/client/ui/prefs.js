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
