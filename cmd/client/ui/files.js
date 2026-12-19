'use strict';
// Only display metadata and deliberate user commands cross the WebView bridge.
const fileTransfer=(()=>{
  let post,back,peers=[],self='',online=false,job=null,last=0,amount=0,speed='';
  const opened=()=>!$('filePanel').hidden;
  function open(value=true){
    $('filePanel').hidden=!value;
    $('chatPanel').classList.toggle('fileView',value);
    if(!value)back();
    else render();
  }
  const bytes=n=>{
    const i=n>=1?Math.min(3,Math.floor(Math.log(n)/Math.log(1024))):0;
    return (n/1024**i).toFixed(i?1:0)+' '+['B','KB','MB','GB'][i];
  };
  function command(code){
    post({type:'fileCommand',code,file:{id:job?.file.id,peer:$('fileTarget').value}});
  }
  const busy=()=>!!job&&!['done','failed'].includes(job.code);
  function reset(){
    const active=busy();
    job=null;peers=[];self='';online=false;speed='';
    if(active)publishUpdate();
    render();
  }
  function receive(m){
    if(m.type==='fileUsers'){
      self=m.code;
      peers=(m.filePeers||[]).filter(p=>p.id!==self);
      const select=$('fileTarget'),selection=select.value;
      select.replaceChildren(...peers.map(p=>new Option(p.name+' · '+p.id.slice(0,6),p.id)));
      if(!peers.length)select.add(new Option('暂无可接收的队友',''));
      if(peers.some(p=>p.id===selection))select.value=selection;
      render();
      return true;
    }
    if(m.type!=='fileStatus')return false;
    if(m.code==='progress'){
      const now=performance.now();
      if(last&&now>last&&m.cursor>amount)speed=bytes((m.cursor-amount)*1000/(now-last))+'/s';
      last=now;amount=m.cursor||0;
    }else if(m.code!=='verifying'){speed='';last=0;amount=0}
    const active=busy();
    job=m.code==='clear'?null:m;
    if(active!==busy())publishUpdate();
    if(m.code==='incoming'&&!$('chatPanel').hidden&&!$('chatInput').value)open();
    render();
    return true;
  }
  function button(id,text,action){
    const b=$(id);
    b.hidden=!text;b.textContent=text||'';b.disabled=!action;
    b.onclick=()=>{if(action==='clear'){job=null;render()}else if(action&&!installing())command(action)};
  }
  function render(){
    const code=job?.code,peer=job?.name||'',f=job?.file;
    const pct=code==='done'?100:Math.min(99,Math.floor((job?.cursor||0)*100/(f?.size||1)));
    const inProgress=['progress','verifying','done'].includes(code);
    const titles={picking:'正在选择文件',selected:'确认发送',incoming:'收到文件邀请',waiting:'等待队友接收',connecting:'正在建立直连',progress:job?.self?'正在发送':'正在接收',verifying:'正在校验文件',done:job?.self?'队友已保存':'已保存到下载目录',failed:'传输未完成'};
    const title=titles[code]||'发文件给队友';
    const target=peer+' · '+(f?.peer||'').slice(0,6);
    const hint=!online?'请先连接文字聊天':!self?'服务端升级到 1.7.0 后可用':!peers.length?'等待使用 1.9.0 及以上版本的队友上线':'本机编号 '+self.slice(0,6)+' · 无需加入语音';
    $('fileTitle').textContent=title;
    $('fileHint').textContent=!job?hint:code==='failed'?job.text:code==='done'&&!job.self?'下载 / AstraVox':(job.self?'发给 ':'来自 ')+target;
    $('fileTitle').classList.toggle('fileProblem',code==='failed');
    $('fileChooser').hidden=!!job;
    $('fileTarget').disabled=!online||!peers.length;
    $('fileCard').hidden=!f?.filename;
    $('fileName').textContent=f?.filename||'';
    $('fileName').title=f?.filename||'';
    $('fileBytes').textContent=(inProgress&&code!=='done'?bytes(job.cursor||0)+' / ':'')+bytes(f?.size||0);
    $('fileProgress').hidden=!inProgress;
    $('fileProgress').value=pct;
    $('filePercent').textContent=inProgress?pct+'%':'';
    $('fileSpeed').textContent=code==='done'?'SHA-256 校验通过':code==='progress'?speed:'';
    $('fileSummary').hidden=!job;
    $('fileSummary').textContent=title+'  ·  '+(code==='progress'?pct+'%':peer)+'   ›';
    $('chatTab').classList.toggle('fileAlert',code==='incoming');
    $('fileFolder').disabled=!self;
    let ok,act,other,alt;
    switch(code){
      case undefined:ok='选择文件';if(online&&peers.length)act='pick';break;
      case 'selected':ok='确认发送';act='send';other='取消';alt='cancel';break;
      case 'incoming':ok='接收并保存';act='accept';other='拒绝';alt='reject';break;
      case 'done':
        if(!job.self){ok='打开目录';act='folder';other='完成';alt='clear'}
        else{ok='完成';act='clear'}
        break;
      case 'failed':ok='返回';act='clear';break;
      case 'picking':case 'verifying':break;
      default:other='取消传输';alt='cancel';
    }
    button('fileMain',ok,act);button('fileAlt',other,alt);
  }
  function init(send,latest){
    post=send;back=latest;
    $('fileOpen').onclick=$('fileSummary').onclick=()=>open();
    $('fileBack').onclick=()=>open(false);
    $('fileFolder').onclick=()=>command('folder');
    render();
  }
  function enter(){
    if(job?.code==='incoming')open();
    return opened();
  }
  return {init,busy,receive,enter,opened,reset,online(value){if(online!==value){online=value;render()}}};
})();
