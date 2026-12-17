'use strict';
// Paint only on state changes. At most one frame is in flight to the local host.
let previewTimer=null,overlayKey='',pendingFrame,painting=false;
let previewStart=0,previewTick=null;
let currentSpeaker=null,lastVoice=0;
function resetSpeaker(){currentSpeaker=null;lastVoice=0}
function stopPreview(){
  if(!previewTimer)return;
  clearTimeout(previewTimer);clearInterval(previewTick);
  previewTimer=previewTick=null;resetSpeaker();
  bus.postMessage({type:'previewStatus',active:false});
}
function previewOverlay(){
  if(previewTimer){stopPreview();drawOverlay(true);return}
  resetSpeaker();
  previewStart=performance.now();
  previewTimer=setTimeout(()=>{stopPreview();drawOverlay(true)},12000);
  previewTick=setInterval(()=>drawOverlay(),95);
  bus.postMessage({type:'previewStatus',active:true});
  drawOverlay(true);
}
function saveOverlayPosition(value){
  if(!/^\d{1,5},\d{1,5}$/.test(value)||value.split(',').some(n=>+n>10000))return;
  localStorage.overlayPosition=value;
  prefs=readPrefs();prefs.corner='custom';
  localStorage.prefs12=JSON.stringify(prefs);
  sharePrefs();drawOverlay(true);
}
async function queueFrame(canvas,corner){
  pendingFrame={canvas,corner};
  if(painting)return;
  painting=true;
  try{
    while(pendingFrame){
      const job=pendingFrame;pendingFrame=null;
      const body=job.canvas?await new Promise(resolve=>job.canvas.toBlob(resolve)):null;
      if(pendingFrame)continue;
      const res=await fetch('/overlay',{method:'POST',body,headers:{
        Authorization:'Bearer '+ticket,'X-Corner':job.corner
      }});
      if(!res.ok)throw Error();
    }
  }catch{
    overlayKey=null;
    hint('悬浮窗显示失败，请重新开启',true);
  }finally{
    painting=false;
    if(pendingFrame)queueFrame(pendingFrame.canvas,pendingFrame.corner);
  }
}
// Keep the current speaker during overlap. Bridge very short gaps between
// syllables, then hand off to an active teammate as soon as the floor clears.
function selectSpeaker(rows,now){
  const previous=rows.find(r=>r[0]===currentSpeaker?.[0]&&r[1]===currentSpeaker?.[1]);
  const active=rows.find(r=>r[2]&&r[0]!==0)||rows.find(r=>r[2]);
  if(previous?.[2]){
    currentSpeaker=previous;lastVoice=now;
  }else if(previous&&!previous[4]&&currentSpeaker[2]&&now-lastVoice<160){
    return currentSpeaker;
  }else if(active){
    currentSpeaker=active;lastVoice=now;
  }else{
    currentSpeaker=previous||rows[0]||null;
  }
  return currentSpeaker;
}
function drawFace(ctx,index,x,y,r){
  const img=portraits[index].image;
  ctx.save();ctx.beginPath();ctx.arc(x,y,r,0,2*Math.PI);ctx.clip();
  if(img.complete&&img.naturalWidth)ctx.drawImage(img,x-r,y-r,2*r,2*r);
  ctx.restore();
}
function drawCompact(ctx,index,talking,accent,opacity,phase){
  const pulse=(1-Math.cos(phase*Math.PI/6))/2;
  ctx.globalAlpha=opacity/100;
  ctx.translate(36,36);
  function circle(r){ctx.beginPath();ctx.arc(0,0,r,0,2*Math.PI)}
  if(talking){
    ctx.save();
    ctx.globalAlpha*=.10+.25*pulse;
    ctx.fillStyle=accent;circle(30+5*pulse);ctx.fill();
    ctx.restore();
  }
  ctx.fillStyle='#111927';circle(28);ctx.fill();
  ctx.save();
  ctx.strokeStyle=talking?accent:'#ffffff55';
  ctx.lineWidth=talking?2+1.6*pulse:1.5;
  if(talking){ctx.shadowColor=accent;ctx.shadowBlur=(3+6*pulse)*ctx.getTransform().a}
  circle(27);ctx.stroke();ctx.restore();
  drawFace(ctx,index,0,0,23);
}
function drawOverlay(force=false){
  const live=attempt?.live&&prefs.overlay;
  const now=performance.now(),compact=prefs.overlayMode==='compact';
  const rows=[];
  if(previewTimer){
    const other=compact&&Math.floor((now-previewStart)/1800)%2===1;
    rows.push([0,$('name').value.trim()||'我',!other,'正在说话'],[1,'星语队友',other,'已静音']);
  }else if(live){
    for(let i=0;i<capacity;i++){
      const p=peers[i-1];
      if(i&&!p)continue;
      const seat=i?seats[i-1].el:$('me');
      const talking=seat.classList.contains('speaking');
      const off=i&&(p.quiet||p.level===0);
      const state=i?(deaf?'耳机关闭':off?'本地静音':seats[i-1].state.textContent):$('myState').textContent;
      rows.push([i,i?p.name:'我 · '+$('name').value.trim(),talking,state,i?!!p.muted:blocked()]);
    }
  }
  let list=rows;
  if(compact&&rows.length){
    const speaker=selectSpeaker(rows,now);
    list=[speaker];
  }else resetSpeaker();
  if(prefs.onlySpeaking)list=list.filter(row=>row[2]);
  if(!list.length){
    if(overlayKey!==''){overlayKey='';queueFrame(null,prefs.corner)}
    return;
  }
  const {horizontal,scale,opacity}=prefs;
  const corner=prefs.corner==='custom'?(localStorage.overlayPosition||'tr'):prefs.corner;
  const phase=compact&&list[0][2]?Math.floor(now/95)%12:0;
  const key=JSON.stringify([compact,phase,!!previewTimer,list,horizontal,scale,corner,opacity,devicePixelRatio,document.documentElement.dataset.accent]);
  if(!force&&key===overlayKey)return;
  overlayKey=key;
  const w=174,h=48;
  const width=compact?72:w*(horizontal?list.length:1),height=compact?72:h*(horizontal?1:list.length);
  // Keep the raster within the host's 2048 x 640, 500000-pixel frame limits.
  const factor=Math.min(2.5,devicePixelRatio*scale/100,(screen.availWidth*devicePixelRatio-40)/width,
    2047/width,639/height,Math.sqrt(499999/(width*height)));
  const canvas=document.createElement('canvas');
  canvas.width=Math.ceil(width*factor);canvas.height=Math.ceil(height*factor);
  const ctx=canvas.getContext('2d');
  ctx.scale(factor,factor);
  const accent=getComputedStyle(document.documentElement).getPropertyValue('--bright').trim()||'#68f1c5';
  if(compact){
    drawCompact(ctx,list[0][0],list[0][2],accent,opacity,phase);
    queueFrame(canvas,corner);return;
  }
  list.forEach(([index,name,talking,state],n)=>{
    ctx.save();ctx.translate(horizontal?n*w:0,horizontal?0:n*h);
    ctx.fillStyle='#101725';ctx.globalAlpha=opacity/100;
    ctx.beginPath();ctx.roundRect(1,1,w-4,h-4,12);ctx.fill();
    ctx.strokeStyle=talking?accent:'#ffffff32';ctx.stroke();
    drawFace(ctx,index,24,23,15);
    ctx.fillStyle='#f5f8ff';ctx.font='600 13px "Microsoft YaHei", sans-serif';
    const chars=Array.from(name);
    while(chars.length&&ctx.measureText(chars.join('')).width>108)chars.pop();
    ctx.fillText(chars.join('')+(chars.join('')!==name?'…':''),48,20,116);
    ctx.font='11px "Microsoft YaHei", sans-serif';
    ctx.fillStyle=/静音|关闭/.test(state)?'#ffa4ac':talking?accent:'#c4d0df';
    ctx.fillText(state,48,36);
    if(talking)[5,11,8,4].forEach((bar,i)=>ctx.fillRect(140+5*i,31-bar/2,2.5,bar));
    ctx.restore();
  });
  queueFrame(canvas,corner);
}
