'use strict';
const portraits=[],cats=[];
let myAvatar=localStorage.avatar||'',draft='',mixTarget=null,avatarTimer,fileRevision=0;
function avatarURL(value,i){
  if(/^cat[0-4]$/.test(value))return cats[+value[3]];
  return value?.startsWith('data:image/jpeg;base64,')?value:cats[i];
}
function setImage(image,value,i){
  const url=avatarURL(value,i);
  if(image.getAttribute('src')!==url)image.src=url;
}
function paintSeats(){
  portraits.forEach(({button,image,badge},i)=>{
    const p=peers[i-1];
    setImage(image,i?p?.avatar:myAvatar,i);
    if(!i)return;
    button.disabled=!p;
    badge.hidden=!p;
    button.title=p?'调整 '+p.name+' 的音量':'等待加入';
    if(!p)return;
    const silent=p.quiet||p.level===0;
    badge.classList.toggle('silent',silent);
    badge.lastChild.textContent=silent?'静音':p.level+'%';
  });
  if($('mixer').open&&!peers.includes(mixTarget))$('mixer').close();
}
function editLevel(){
  if(!mixTarget||!peers.includes(mixTarget))return;
  $('personal').value=mixTarget.level;
  $('personal').style.setProperty('--fill',mixTarget.level+'%');
  $('personalValue').textContent=mixTarget.level+'%';
  $('silence').textContent=mixTarget.quiet?'取消静音':'单独静音';
  $('silence').setAttribute('aria-pressed',!!mixTarget.quiet);
  updateVolumes();paintSeats();drawOverlay();
}
function publishAvatar(){
  clearTimeout(avatarTimer);
  const a=attempt;
  if(!a?.profiles)return;
  const value=localStorage.shareAvatar==='yes'?myAvatar:'';
  if(value===(a.lastAvatar||''))return;
  const delay=(a.avatarTime||0)+1100-Date.now();
  if(delay>0){avatarTimer=setTimeout(publishAvatar,delay);return}
  send(a.ws,{type:'avatar',avatar:value});
  a.lastAvatar=value;a.avatarTime=Date.now();
}
function selectAvatar(value){
  fileRevision++;
  draft=value;
  setImage($('avatarSample').firstChild,value,0);
  Array.from($('cats').children).forEach((el,i)=>el.setAttribute('aria-pressed',value==='cat'+i));
  $('fileInfo').textContent='支持 JPG、PNG、WebP，最大 8 MB。自动居中裁剪。';
  $('saveProfile').disabled=false;
}
async function uploadAvatar(){
  const file=$('avatarFile').files[0];
  if(!file)return;
  $('avatarFile').value='';
  const revision=++fileRevision;
  $('saveProfile').disabled=true;
  let bitmap;
  try{
    if(file.size>8*1024*1024||!/^image\/(jpeg|png|webp)$/.test(file.type))throw Error();
    bitmap=await createImageBitmap(file);
    if(revision!==fileRevision)return;
    const canvas=document.createElement('canvas');
    canvas.width=canvas.height=96;
    const ctx=canvas.getContext('2d'),s=Math.min(bitmap.width,bitmap.height);
    ctx.fillStyle='#25324a';ctx.fillRect(0,0,96,96);
    ctx.imageSmoothingQuality='high';
    ctx.drawImage(bitmap,(bitmap.width-s)/2,(bitmap.height-s)/2,s,s,0,0,96,96);
    for(const quality of [.88,.76,.60,.42,.28]){
      const url=canvas.toDataURL('image/jpeg',quality);
      if(url.length<=8192){selectAvatar(url);return}
    }
    throw Error();
  }catch{
    if(revision===fileRevision){
      $('fileInfo').textContent='图片读取失败，请选择 8 MB 以内的 JPG、PNG 或 WebP。';
      $('saveProfile').disabled=false;
    }
  }finally{bitmap?.close()}
}
function openProfile(){
  selectAvatar(myAvatar);
  $('shareAvatar').checked=localStorage.shareAvatar==='yes';
  $('sharing').textContent=attempt?.answered&&!attempt.profiles?'当前服务端仅支持本机显示。互看头像需服务端 v1.2.0。':'仅分享 96 × 96 缩略图。互看需服务端 v1.2.0 和新版客户端。';
  $('profile').showModal();
}
function initGame(){
  $('avatarSample').append(new Image());
  const labels=['薄荷猫','橘猫','丁香猫','蓝猫','粉猫'];
  document.querySelectorAll('.portrait').forEach((node,i)=>{
    const svg=node.firstElementChild;
    svg.setAttribute('xmlns','http://www.w3.org/2000/svg');
    svg.setAttribute('width','128');svg.setAttribute('height','128');
    cats.push('data:image/svg+xml;charset=utf-8,'+encodeURIComponent(svg.outerHTML));
    const preset=document.createElement('button');
    preset.title=labels[i];preset.append(svg);
    preset.onclick=()=>selectAvatar('cat'+i);
    $('cats').append(preset);
    const button=document.createElement('button'),image=new Image(),badge=document.createElement('b');
    image.alt='';image.onload=()=>drawOverlay(true);
    button.className='portrait';button.title='更换我的头像';
    badge.innerHTML='<svg viewBox="0 0 24 24">'+(i?
      '<path d="M3 9h4l6-5v16l-6-5H3zM16 9q3 3 0 6m3-9q6 6 0 12"/>':
      '<path d="M4 20l1-5L16 4l4 4-11 11zM14 6l4 4"/>')+'</svg>';
    badge.append(document.createTextNode(''));
    button.append(image,badge);node.replaceWith(button);
    portraits.push({button,image,badge});
    button.onclick=()=>{
      if(!i)return openProfile();
      mixTarget=peers[i-1];
      if(!mixTarget)return;
      $('mixName').textContent=mixTarget.name;
      editLevel();$('mixer').showModal();
    };
  });
  $('personal').oninput=()=>{mixTarget.level=+$('personal').value;mixTarget.quiet=false;editLevel()};
  $('silence').onclick=()=>{mixTarget.quiet=!mixTarget.quiet;editLevel()};
  $('normal').onclick=()=>{mixTarget.level=100;mixTarget.quiet=false;editLevel()};
  $('closeMix').onclick=()=>$('mixer').close();
  $('upload').onclick=()=>$('avatarFile').click();
  $('avatarFile').onchange=uploadAvatar;
  $('resetAvatar').onclick=()=>selectAvatar('');
  $('cancelProfile').onclick=()=>$('profile').close();
  $('saveProfile').onclick=()=>{
    localStorage.avatar=myAvatar=draft;
    localStorage.shareAvatar=$('shareAvatar').checked?'yes':'no';
    paintSeats();publishAvatar();$('profile').close();
  };
}
