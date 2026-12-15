'use strict';
// Paint only on state changes. At most one frame is in flight to the local host.
let previewTimer=null,overlayKey='',pendingFrame,painting=false;
function stopPreview(){clearTimeout(previewTimer);previewTimer=null}
function previewOverlay(){
  stopPreview();
  previewTimer=setTimeout(()=>{previewTimer=null;drawOverlay()},5000);
  drawOverlay(true);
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
function drawOverlay(force=false){
  const live=attempt?.live&&prefs.overlay;
  const rows=[];
  if(previewTimer){
    rows.push([0,$('name').value.trim()||'我',true,'正在说话'],[1,'星语队友',false,'已静音']);
  }else if(live){
    for(let i=0;i<capacity;i++){
      const p=peers[i-1];
      if(i&&!p)continue;
      const seat=i?seats[i-1].el:$('me');
      const talking=seat.classList.contains('speaking');
      const off=i&&(p.quiet||p.level===0);
      const state=i?(deaf?'耳机关闭':off?'本地静音':seats[i-1].state.textContent):$('myState').textContent;
      rows.push([i,i?p.name:'我 · '+$('name').value.trim(),talking,state]);
    }
  }
  const list=prefs.onlySpeaking?rows.filter(row=>row[2]):rows;
  if(!list.length){
    if(overlayKey!==''){overlayKey='';queueFrame(null,prefs.corner)}
    return;
  }
  const {horizontal,scale,corner,opacity}=prefs;
  const key=JSON.stringify([list,horizontal,scale,corner,opacity,devicePixelRatio,document.documentElement.dataset.accent]);
  if(!force&&key===overlayKey)return;
  overlayKey=key;
  const w=174,h=48;
  const width=w*(horizontal?list.length:1),height=h*(horizontal?1:list.length);
  const factor=Math.min(2.5,devicePixelRatio*scale/100,(screen.availWidth*devicePixelRatio-40)/width);
  const canvas=document.createElement('canvas');
  canvas.width=Math.ceil(width*factor);canvas.height=Math.ceil(height*factor);
  const ctx=canvas.getContext('2d');
  ctx.scale(factor,factor);
  const accent=getComputedStyle(document.documentElement).getPropertyValue('--bright').trim()||'#68f1c5';
  list.forEach(([index,name,talking,state],n)=>{
    ctx.save();ctx.translate(horizontal?n*w:0,horizontal?0:n*h);
    ctx.fillStyle='#101725';ctx.globalAlpha=opacity/100;
    ctx.beginPath();ctx.roundRect(1,1,w-4,h-4,12);ctx.fill();
    ctx.strokeStyle=talking?accent:'#ffffff32';ctx.stroke();
    const img=portraits[index].image;
    ctx.save();ctx.beginPath();ctx.arc(24,23,15,0,2*Math.PI);ctx.clip();
    if(img.complete&&img.naturalWidth)ctx.drawImage(img,9,8,30,30);
    ctx.restore();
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
