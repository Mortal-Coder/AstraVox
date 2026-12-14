// One update state for both windows. Only the main window contacts the native
// bridge. Keep the invitation and all device preferences out of HTTP requests.
const update={phase:'idle',version:'',message:'点击检查，获取最新正式版。'};
let interrupted=false;
const installing=()=>update.phase==='installing';
const updateBusy=()=>!!(session||testing||acquiring||autoTimer||!ready);
const pendingUpdate=()=>['checking','downloading','installing'].includes(update.phase);

function publishUpdate(open=false){
  const busy=updateBusy();
  if(busy&&pendingUpdate())interrupted=true;
  $('gear').classList.toggle('hasUpdate',!!update.version);
  $('gearText').textContent=update.version?'有更新':'设置';
  $('gear').title=update.version?'版本更新 · v'+update.version:'偏好设置';
  bus.postMessage({type:'update',...update,busy,open:open&&!!update.version});
}
function setUpdate(phase,message,version=update.version){
  Object.assign(update,{phase,message,version});
  publishUpdate();
}
async function requestUpdate(action){
  const r=await fetch('/updates/'+action,{
    method:'POST',credentials:'omit',referrerPolicy:'same-origin',
    headers:{Authorization:'Bearer '+ticket,'X-Duo-Version':update.version}
  });
  if(!r.ok)throw new Error('更新服务暂不可用，请稍后重试。');
  const data=await r.json();
  if(data.error)throw new Error(data.error);
  return data;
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
  setUpdate('downloading','正在下载并校验 v'+update.version+'…');
  try{
    await requestUpdate('download');
    if(interrupted||updateBusy()||(auto&&prefs.updateMode!=='auto')){
      await requestUpdate('discard');
      setUpdate('available','已暂停本次升级，空闲后可手动更新至 v'+update.version+'。');
      return;
    }
    setUpdate('installing','校验通过，正在重启星语…');
    render();
    await requestUpdate('install');
  }catch(e){
    if(!ready)return;
    setUpdate('error',e.message||'更新失败，请重试。');
    render();
  }
}
