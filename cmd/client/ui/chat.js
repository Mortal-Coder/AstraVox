'use strict';
// Only the save preference goes into localStorage. History uses a separate
// authenticated loopback socket and never enters the room signaling channel.
const roomChat=(()=>{
  let visible=false, unread=0, asCode=false, sequence=0, pending=null, noticeTimer;
  let historySocket, room='', generation=0, loading=false, confirmTimer, clearing=null;
  const stampFormat=new Intl.DateTimeFormat('zh-CN',{hour:'2-digit',minute:'2-digit',hour12:false});
  const dateFormat=new Intl.DateTimeFormat('zh-CN',{year:'numeric',month:'2-digit',day:'2-digit'});
  function warning(text=''){
    $('historyWarning').textContent=text;
    $('historyWarning').hidden=!text;
  }
  function cancelClear(){
    clearTimeout(confirmTimer);confirmTimer=null;
    $('clearChat').textContent='清空记录';
  }
  function storageControls(){
    $('clearChat').disabled=!room||loading||!!clearing||historySocket?.readyState!==WebSocket.OPEN;
    $('chatEmptyTip').textContent=$('saveChat').checked?'聊天记录仅保存在本机':'已停止保存新消息';
  }
  function disconnectHistory(){
    loading=false;clearing=null;cancelClear();storageControls();
    if(room)warning('本机记录连接中断，请重启客户端。语音和聊天仍可使用。');
  }
  function historyCommand(type,fields={}){
    if(!room)return;
    const ws=historySocket,job={type,chatID:generation,...fields};
    if(ws.readyState===WebSocket.CONNECTING){
      ws.addEventListener('open',()=>send(ws,job),{once:true});
    }else if(ws.readyState===WebSocket.OPEN)send(ws,job);
    else disconnectHistory();
  }
  function selectRoom(){
    const next=session?.info.invite||$('invite').value.trim();
    if(room===next)return;
    resetHistory();
    if(!/^duo1\/[\d.]+:\d+\/[\w-]{43}\/[\w-]{43}$/.test(next))return;
    room=next;loading=true;
    historyCommand('load',{invite:room});
  }
  function resetHistory(){
    generation++;room='';loading=false;clearing=null;cancelClear();warning();notice();
    $('chatList').replaceChildren();clearUnread();$('chatEmpty').hidden=false;
    storageControls();
  }
  function historyReply(event){
    const m=JSON.parse(event.data);
    if(!room||m.generation!==generation)return;
    const list=$('chatList');
    if(m.type==='load'){
      loading=false;
      if(!m.failed){
        // The live channel may already have delivered newer messages.
        const older=document.createDocumentFragment();
        for(const entry of m.entries||[])older.append(makeRow(entry));
        list.prepend(older);
        while(list.childElementCount>100)list.firstElementChild.remove();
        if(visible&&unread===0)latest();
      }else warning('无法读取本机记录，原文件已保留。可清空后重试。');
    }else if(m.type==='clear'){
      if(!m.failed){
        for(const row of clearing||[])row.remove();
        if(!list.childElementCount)clearUnread();
        warning();notice('已清空本机的本房间记录');
      }else warning('清空失败，请检查本机目录权限');
      clearing=null;
    }else if(m.type==='save'&&m.failed){
      warning('消息未能保存到本机，请检查磁盘空间和目录权限');
    }
    $('chatEmpty').hidden=!!list.childElementCount;
    storageControls();
  }
  function clearHistory(){
    if(!confirmTimer){
      $('clearChat').textContent='确认清空？';
      confirmTimer=setTimeout(cancelClear,4000);
      return;
    }
    cancelClear();
    clearing=Array.from($('chatList').children);
    storageControls();historyCommand('clear');
  }
  const typing=()=>visible && document.hasFocus() && document.activeElement===$('chatInput');
  const count=()=>attempt?.live&&attempt.chat?attempt.chatPeers||0:0;
  const online=()=>count()>0 && attempt.ws.readyState===WebSocket.OPEN;
  function notice(text=''){
    clearTimeout(noticeTimer);
    $('chatNotice').textContent=text;
    $('chatNotice').hidden=!text;
    if(text)noticeTimer=setTimeout(()=>notice(),4200);
  }
  function bottom(){
    const box=$('chatList');
    return box.scrollHeight-box.scrollTop-box.clientHeight<32;
  }
  function clearUnread(){
    unread=0;$('chatBadge').hidden=$('chatLatest').hidden=true;
  }
  function latest(){
    $('chatList').scrollTop=$('chatList').scrollHeight;
    if(visible&&!document.hidden)clearUnread();
  }
  function validation(text){
    if([...text].length>300)return '最多发送 300 个字符';
    if(asCode&&text.includes('\n'))return '组队码需放在一行';
    if(/[\u0000-\u0009\u000b-\u001f\u007f-\u009f\u2028-\u202e\u2066-\u2069]/u.test(text))return '请删除不可见控制字符';
    return '';
  }
  function compose(){
    const input=$('chatInput'),text=input.value.trim();
    const error=validation(text);
    $('chatSize').textContent=[...text].length+'/300';
    $('chatSize').classList.toggle('invalid',!!error);
    $('teamCode').setAttribute('aria-pressed',asCode);
    input.placeholder=asCode?'粘贴游戏组队码，整行发送':'输入消息，Enter 发送';
    input.disabled=!online();
    $('teamCode').disabled=input.disabled||!!pending;
    $('chatSend').disabled=input.disabled||!!pending||!text||!!error;
    $('chatSend').textContent=pending?'发送中':'发送';
    $('chatNotice').hidden=!error&&!$('chatNotice').textContent;
    if(error&&$('chatNotice').textContent!==error)notice(error);
  }
  function render(){
    const n=count(),total=peers.filter(Boolean).length;
    $('chatInfo').textContent=!attempt?.live?(room?'本机记录 · 加入语音后可发消息':'填入房间邀请码可查看本机记录'):
      !attempt.chat?'服务端需升级至 1.5.0 才能聊天':
      !total?'等待队友加入语音房间':
      !n?'队友需升级至 1.7.0 才能聊天':
      n<total?'仅 '+n+' / '+total+' 位队友支持聊天':'可发送给 '+n+' 位队友';
    $('chatEmpty').hidden=!!$('chatList').childElementCount;
    $('chatTab').hidden=testing;
    $('copyRoom').hidden=!attempt?.live;
    compose();
  }
  function tab(open){
    visible=open;cancelClear();
    $('sidePanel').classList.toggle('chatting',visible);
    $('soundTab').setAttribute('aria-pressed',!visible);
    $('chatTab').setAttribute('aria-pressed',visible);
    $('chatPanel').hidden=!visible;
    if(visible){selectRoom();render();latest();if(online())$('chatInput').focus()}
    syncMic();
  }
  async function copy(button,body){
    try{
      await navigator.clipboard.writeText(body.textContent);
      button.textContent='已复制';
      setTimeout(()=>{button.textContent='复制'},1500);
    }catch{
      const range=document.createRange();range.selectNodeContents(body);
      const selection=window.getSelection();selection.removeAllRanges();selection.addRange(range);
      notice('已选中文字，请按 Ctrl+C 复制');
    }
  }
  function makeRow(m){
    const row=document.createElement('div');
    row.className='chatRow'+(m.self?' mine':'')+(m.teamCode?' codeRow':'');
    const meta=document.createElement('div'),name=document.createElement('strong'),stamp=document.createElement('span');
    name.textContent=m.self?'我':m.name;
    const time=new Date(m.at||Date.now()),day=dateFormat.format(time);
    stamp.textContent=(day===dateFormat.format(new Date())?'':day+' ')+stampFormat.format(time);
    stamp.title=time.toLocaleString('zh-CN');
    meta.className='chatMeta';meta.append(name,stamp);
    const bubble=document.createElement('div'),body=document.createElement('div'),button=document.createElement('button');
    bubble.className='chatBubble';body.className='chatText';body.textContent=m.text;
    if(m.teamCode){
      const tag=document.createElement('small');tag.textContent='游戏组队码';bubble.append(tag);
    }
    button.textContent='复制';button.title=m.teamCode?'复制游戏组队码':'复制整条消息';
    button.onclick=()=>copy(button,body);
    bubble.append(body,button);row.append(meta,bubble);
    return row;
  }
  function append(m){
    const list=$('chatList'),stick=bottom()||!!m.self;
    list.append(makeRow(m));
    if($('saveChat').checked){
      historyCommand('save',{name:m.name,text:m.text,self:!!m.self,teamCode:!!m.teamCode});
    }
    if(list.childElementCount>100)list.firstElementChild.remove();
    $('chatEmpty').hidden=true;
    if(visible&&stick&&!document.hidden)latest();
    else if(!m.self){
      $('chatBadge').textContent=String(Math.min(99,++unread));
      $('chatBadge').hidden=false;$('chatLatest').hidden=!visible;
    }
  }
  function receive(m){
    if(!attempt?.chat)return;
    if(m.type==='chat'&&m.text)append(m);
    if(!pending||m.chatID!==pending.id)return;
    const job=pending;pending=null;clearTimeout(job.timer);
    if(m.type==='chatError'){
      notice(({slow:'发送太快，请稍后重试',invalid:'请检查消息长度与格式',offline:'语音未连接'})[m.code]||'未转发，请确认队友在线后重试');
    }else if(m.self){
      if($('chatInput').value===job.draft){$('chatInput').value='';asCode=false}
      notice(m.chatPeers<job.target?'仅转发给 '+m.chatPeers+' 位队友':'');
    }
    compose();
  }
  function submit(){
    const draft=$('chatInput').value,text=draft.trim();
    if(!online()||pending||!text||validation(text))return;
    notice();
    const id=++sequence;
    pending={id,draft,target:count(),timer:setTimeout(()=>{
      pending=null;notice('未收到服务端确认，请先核对再重发');compose();
    },6500)};
    send(attempt.ws,{type:'chat',chatID:id,text,teamCode:asCode});
    compose();$('chatInput').focus();
  }
  function reset(){
    clearTimeout(pending?.timer);pending=null;asCode=false;
    resetHistory();$('chatInput').value='';notice();
    if(!session&&visible)tab(false);
  }
  function init(){
    historySocket=socket('history');
    historySocket.onmessage=historyReply;
    historySocket.onclose=disconnectHistory;
    $('invite').addEventListener('input',()=>{selectRoom();render()});
    $('saveChat').checked=localStorage.saveChats!=='false';
    $('saveChat').onchange=()=>{
      localStorage.saveChats=String($('saveChat').checked);
      storageControls();
      notice($('saveChat').checked?'将加密保存新消息':'已停止保存新消息，已有记录仍保留');
    };
    $('clearChat').onclick=clearHistory;
    storageControls();
    $('copyRoom').onclick=async()=>{
      const current=session;
      if(!attempt?.live||!current)return;
      try{
        await navigator.clipboard.writeText(current.info.invite);
        if(current===session)hint('已复制房间邀请码，请仅私发给可信队友');
      }catch{
        if(current===session)hint('复制失败，请从 invite.txt 中复制房间邀请码',true);
      }
    };
    $('soundTab').onclick=()=>tab(false);
    $('chatTab').onclick=()=>tab(true);
    $('chatLatest').onclick=latest;
    $('chatList').onscroll=()=>{if(visible&&bottom()&&!document.hidden)clearUnread()};
    document.addEventListener('visibilitychange',()=>{if(visible&&!document.hidden&&bottom())clearUnread()});
    $('teamCode').onclick=()=>{asCode=!asCode;notice();compose();$('chatInput').focus()};
    $('chatSend').onclick=submit;
    $('chatInput').oninput=()=>{notice();compose()};
    $('chatInput').onkeydown=e=>{
      if(e.isComposing||e.keyCode===229)return;
      if(e.key==='Escape'){$('chatInput').blur();return}
      if(e.key==='Enter'&&!e.shiftKey){e.preventDefault();if(!e.repeat)submit()}
    };
    $('chatInput').onfocus=$('chatInput').onblur=()=>syncMic();
    window.addEventListener('focus',()=>{if(visible)syncMic()});
    window.addEventListener('blur',()=>{if(visible)syncMic()});
  }
  return {init,reset,receive,render,typing,selectRoom};
})();
