// One update state for both windows. Only the main window contacts the native
// bridge. Keep the invitation and all device preferences out of HTTP requests.
const update={phase:'idle',received:0,total:0,percent:0,version:'',message:'点击检查，获取最新正式版。'};
let interrupted=false;
const installing=()=>update.phase==='installing';
const updateBusy=()=>!!(session||testing||acquiring||autoTimer||!ready);
const pendingUpdate=()=>['checking','preparing','downloading','verifying','installing'].includes(update.phase);

function publishUpdate(open=false){
  const busy=updateBusy();
  if(busy&&pendingUpdate())interrupted=true;
  $('gear').classList.toggle('hasUpdate',!!update.version);
  const label={preparing:'准备中',downloading:'下载 '+update.percent+'%',verifying:'校验中',installing:'安装中'}[update.phase];
  $('quickProgress').hidden=!label;
  $('quickProgress').value=update.percent;
  $('gearText').textContent=label||(update.version?'有更新':'设置');
  $('gear').title=update.version?'版本更新 · v'+update.version:'偏好设置';
  bus.postMessage({type:'update',...update,busy,open:open&&!!update.version});
}
function setUpdate(phase,message,version=update.version){
  if(!['downloading','verifying','installing'].includes(phase))Object.assign(update,{received:0,total:0,percent:0});
  Object.assign(update,{phase,message,version});
  publishUpdate();
}
async function requestUpdate(action){
  const r=await fetch('/updates/'+action,{
    method:'POST',credentials:'omit',referrerPolicy:'same-origin',
    headers:{Authorization:'Bearer '+ticket,'X-Duo-Version':update.version}
  });
  if(!r.ok)throw new Error('更新服务暂不可用，请稍后重试。');
  if(action==='download')return readProgress(r);
  const data=await r.json();
  if(data.error)throw new Error(data.error);
  return data;
}
// A network chunk can split a UTF-8 character or contain several events.
// Only the final verified event permits the separate install request.
async function readProgress(response){
  const stream=response.body.pipeThrough(new TextDecoderStream());
  const reader=stream.getReader();
  const incomplete=new Error('更新数据不完整，请重新检查更新。');
  let buffer='',verified=false;
  try{
    while(true){
      const {done,value}=await reader.read();
      if(done)break;
      const lines=(buffer+value).split('\n');
      buffer=lines.pop();
      for(const line of lines){
        if(verified)throw incomplete;
        const m=JSON.parse(line);
        if(m.error)throw new Error(m.error);
        if(m.phase==='preparing')continue;
        if(m.phase==='verified'){
          if(update.phase!=='verifying'||m.version!==update.version)throw incomplete;
          verified=true;
          continue;
        }
        const {phase,total,received=0}=m;
        if(!['downloading','verifying'].includes(phase)||!Number.isSafeInteger(total)||total<=0||
           !Number.isSafeInteger(received)||received<update.received||received>total||
           (update.total&&update.total!==total)||(phase==='verifying'&&received!==total))throw incomplete;
        Object.assign(update,{received,total,percent:Math.floor(received*100/total)});
        setUpdate(phase,phase==='verifying'?'下载完成，正在校验安装包…':'正在下载 v'+update.version);
      }
    }
    if(!verified||buffer.trim())throw incomplete;
  }finally{
    reader.cancel().catch(()=>{});
  }
}
function startUpdates(){
  if(nativeShell&&prefs.updateMode!=='manual'&&!sessionStorage.updateChecked){
    sessionStorage.updateChecked='1';
    checkUpdate(prefs.updateMode==='auto');
  }
}
async function checkUpdate(auto=false){
  if(pendingUpdate()||!ready)return;
  interrupted=updateBusy();
  setUpdate('checking','正在检查 GitHub 最新正式版…','');
  try{
    const {version}=await requestUpdate('check');
    if(!version){setUpdate('current','已是最新版本。');return}
    setUpdate('available','发现新版本 v'+version+'。更新完成后会自动重启。',version);
    if(auto&&prefs.updateMode==='auto'&&!interrupted)installClient(true);
  }catch(e){setUpdate('error',e.message||'检查失败，请稍后重试。')}
}
async function installClient(auto=false){
  if(!update.version||pendingUpdate()||updateBusy()){publishUpdate();return}
  interrupted=false;
  setUpdate('preparing','正在准备下载 v'+update.version+'…');
  try{
    await requestUpdate('download');
    if(interrupted||updateBusy()||(auto&&prefs.updateMode!=='auto')){
      await requestUpdate('discard');
      setUpdate('available','已暂停本次升级，空闲后可手动更新至 v'+update.version+'。');
      return;
    }
    setUpdate('installing','校验通过，正在启动安装程序…');
    render();
    await requestUpdate('install');
  }catch(e){
    if(!ready)return;
    setUpdate('error',e.message||'更新失败，请重试。');
    render();
  }
}
