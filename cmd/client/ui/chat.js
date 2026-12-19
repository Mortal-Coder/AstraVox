'use strict';
// Only the save preference goes into localStorage. Local history uses a separate
// authenticated loopback socket and never enters the room signaling channel.
const roomChat=(()=>{
  let visible=false, unread=0, asCode=false, sequence=0, pending=null, noticeTimer;
  let historySocket, room='', generation=0, loading=false, confirmTimer, clearing=null;
  let channel=null, reconnectTimer, tries=0, state='', sender='', cursor=0, epoch='', initial=false;
  let retry=null, lastAlert=0, stopped=false;
  const randomID=()=>Array.from(crypto.getRandomValues(new Uint8Array(16)),x=>x.toString(16).padStart(2,'0')).join('');
  const connected=()=>state==='online'&&channel?.readyState===WebSocket.OPEN;
  const reading=()=>visible&&!fileTransfer.opened()&&!document.hidden&&document.hasFocus();
  const trayPrefix=()=>unread?unread+' 条未读 · ':'';
  function disconnect(){
    clearTimeout(reconnectTimer);
    const old=channel;channel=null;old?.close();fileTransfer.reset();
    state='';
  }
  function reconnect(delay=0){
    disconnect();
    if(stopped||!room||loading)return;
    if(!$('name').value.trim()){state='name';render();return}
    state=delay?'waiting':'connecting';render();
    reconnectTimer=setTimeout(connectText,delay);
  }
  function connectText(){
    if(!room||stopped||loading)return;
    const ws=channel=socket('messages');
    state='connecting';render();
    ws.onopen=()=>{
      if(ws!==channel)return;
      send(ws,{type:'subscribe',name:$('name').value.trim(),invite:room,sender,epoch,cursor});
    };
    ws.onmessage=e=>{
      if(ws!==channel)return;
      const m=JSON.parse(e.data);
      if(fileTransfer.receive(m))return;
      if(m.type==='error'){
        state=m.code;render();return;
      }
      if(m.type==='begin'){
        if($('remember').checked)send(ctrl,{type:'rememberText',invite:room});
        state='syncing';initial=!epoch||epoch!==m.epoch;
        epoch=m.epoch;cursor=m.cursor||0;
        historyCommand('sync',{sender,epoch,cursor,code:'begin'});
        render();return;
      }
      if(m.type==='messages'&&m.epoch===epoch){
        const batch=[];
        for(const item of m.items||[]){
          if(item.cursor<=cursor)continue;
          cursor=item.cursor;batch.push(item);
          append(item,initial);
          if(item.self&&item.nonce)accepted(item.nonce);
        }
        if(batch.length)historyCommand('sync',{sender,epoch,cursor,items:batch,remember:$('saveChat').checked});
        return;
      }
      if(m.type==='synced'){
        state='online';initial=false;tries=0;render();
        if(pending?.nonce)transmit();
        return;
      }
      if(m.type==='sent')accepted(m.nonce);
      if(m.type==='chatError'&&pending&&m.nonce===pending.nonce){
        failSend(({slow:'发送太快，请稍后重试',storage:'服务器未能保存，请重试',invalid:'消息格式有误'})[m.code]||'发送失败，请重试');
      }
    };
    ws.onclose=()=>{
      if(ws!==channel)return;
      channel=null;fileTransfer.reset();
      if(['invalid','pin','legacy','denied'].includes(state)){
        // Servers before 1.6 return 403 for the new route. No retry loop there.
        render();return;
      }
      reconnect(Math.min(30000,1000*2**Math.min(tries++,5)));
    };
  }
  function shutdown(){stopped=true;disconnect();historySocket?.close()}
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
    $('clearChat').disabled=!room||loading||state==='syncing'||!!clearing||historySocket?.readyState!==WebSocket.OPEN;
    $('chatEmptyTip').textContent=connected()?'队友上线后也能收到':'文字聊天无需开启麦克风';
  }
  function disconnectHistory(){
    loading=false;clearing=null;cancelClear();storageControls();
    if(room&&!stopped){
      warning('本机记录不可用，仍可在线聊天');
      if(!sender){sender=randomID();reconnect()}
    }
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
    disconnect();sender='';epoch='';cursor=0;tries=0;retry=null;
    clearTimeout(pending?.timer);pending=null;asCode=false;$('chatInput').value='';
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
      cursor=m.cursor||0;epoch=m.epoch||'';sender=m.sender||randomID();
      reconnect();
    }else if(m.type==='clear'){
      if(!m.failed){
        for(const row of clearing||[])row.remove();
        if(!list.childElementCount)clearUnread();else markDays();
        warning();notice('已清空本机的本房间记录');
      }else warning('清空失败，请检查本机目录权限');
      clearing=null;
    }else if((m.type==='save'||m.type==='sync')&&m.failed){
      warning('消息未能保存到本机，请检查磁盘空间和目录权限');
    }
    markDays();$('chatEmpty').hidden=!!list.childElementCount;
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
  const legacy=()=>count()>0&&attempt.ws.readyState===WebSocket.OPEN;
  const online=()=>connected()||legacy();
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
    if(unread){unread=0;desktopState()}$('chatBadge').hidden=$('chatLatest').hidden=true;
  }
  function latest(){
    $('chatList').scrollTop=$('chatList').scrollHeight;
    if(reading())clearUnread();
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
    $('chatSend').textContent=pending?'发送中':retry?.draft===input.value?'重试':'发送';
    $('chatNotice').hidden=!error&&!$('chatNotice').textContent;
    if(error&&$('chatNotice').textContent!==error)notice(error);
  }
  function render(){
    const legacyRoom=attempt?.live&&!attempt.separate;
    const info=connected()?'文字在线 · 可发送离线消息':
      legacyRoom?(!attempt.chat?'服务端需升级至 1.5.0 才能聊天':
        legacy()?'仅实时聊天 · '+count()+' 位队友':!peers.some(Boolean)?'等待队友加入语音房间':'队友需升级至 1.7.0 才能聊天'):
      !room?'填入邀请码即可聊天，无需开麦':
      ({syncing:'同步消息中…',waiting:'文字离线 · 正在重连',denied:'请检查邀请码或升级服务端至 1.6.0',legacy:'服务端需升级至 1.6.0',invalid:'请检查房间邀请码',pin:'服务器证书不匹配',name:'请填写昵称'})[state]||'正在连接文字聊天…';
    $('chatInfo').textContent=info;
    $('chatInfo').classList.toggle('online',connected());
    $('chatReconnect').hidden=!room||!['waiting','denied','pin','legacy'].includes(state);
    $('chatPolicy').hidden=!connected()&&state!=='syncing';
    storageControls();
    fileTransfer.online(connected());
    $('chatEmpty').hidden=!!$('chatList').childElementCount;
    $('chatTab').hidden=testing;
    $('copyRoom').hidden=!attempt?.live&&!connected();
    compose();
  }
  function tab(open){
    visible=open;cancelClear();
    $('sidePanel').classList.toggle('chatting',visible);
    $('soundTab').setAttribute('aria-pressed',!visible);
    $('chatTab').setAttribute('aria-pressed',visible);
    $('chatPanel').hidden=!visible;
    if(visible){
      selectRoom();render();
      if(!fileTransfer.enter()){latest();if(online())$('chatInput').focus()}
    }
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
  function markDays(){
    let previous='';
    for(const row of $('chatList').children){
      row.classList.toggle('newDay',row.dataset.day!==previous);
      previous=row.dataset.day;
    }
  }
  function makeRow(m){
    const row=document.createElement('div');
    row.className='chatRow'+(m.self?' mine':'')+(m.teamCode?' codeRow':'');
    const meta=document.createElement('div'),name=document.createElement('strong'),stamp=document.createElement('span');
    name.textContent=m.self?'我':m.name;
    const time=new Date(m.at||Date.now()),day=dateFormat.format(time);
    const yesterday=new Date();yesterday.setDate(yesterday.getDate()-1);
    row.dataset.day=day;
    row.dataset.label=day===dateFormat.format(new Date())?'今天':day===dateFormat.format(yesterday)?'昨天':day;
    stamp.textContent=stampFormat.format(time);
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
  function append(m,silent=false){
    const list=$('chatList'),stick=bottom()||!!m.self;
    const row=makeRow(m);
    row.classList.toggle('newDay',list.lastElementChild?.dataset.day!==row.dataset.day);
    list.append(row);
    if(!m.cursor&&$('saveChat').checked){
      historyCommand('save',{name:m.name,text:m.text,self:!!m.self,teamCode:!!m.teamCode});
    }
    if(list.childElementCount>(m.cursor?1000:100)){
      list.firstElementChild.remove();list.firstElementChild.classList.add('newDay');
    }
    $('chatEmpty').hidden=true;
    if(reading()&&stick)latest();
    else if(!m.self&&!silent){
      unread=Math.min(1000,unread+1);
      $('chatBadge').textContent=unread>99?'99+':String(unread);
      desktopState();
      if((document.hidden||!document.hasFocus())&&Date.now()-lastAlert>15000){
        lastAlert=Date.now();send(ctrl,{type:'unread',chatID:unread});
      }
      $('chatBadge').hidden=false;$('chatLatest').hidden=!visible;
    }
  }
  function receive(m){
    if(!attempt?.chat)return;
    if(m.type==='chat'&&m.text)append(m);
    if(!pending||pending.nonce||m.chatID!==pending.id)return;
    const job=pending;pending=null;clearTimeout(job.timer);
    if(m.type==='chatError'){
      notice(({slow:'发送太快，请稍后重试',invalid:'请检查消息长度与格式',offline:'语音未连接'})[m.code]||'未转发，请确认队友在线后重试');
    }else if(m.self){
      if($('chatInput').value===job.draft){$('chatInput').value='';asCode=false}
      notice(m.chatPeers<job.target?'仅转发给 '+m.chatPeers+' 位队友':'');
    }
    compose();
  }
  function accepted(nonce){
    const job=pending?.nonce===nonce?pending:retry?.nonce===nonce?retry:null;
    if(!job)return;
    clearTimeout(job.timer);
    if(job===pending)pending=null;
    if(job===retry)retry=null;
    if($('chatInput').value===job.draft){$('chatInput').value='';asCode=false}
    notice();compose();
  }
  function failSend(reason){
    if(!pending)return;
    clearTimeout(pending.timer);retry=pending;pending=null;
    notice(reason);compose();
  }
  function transmit(){
    const job=pending;
    clearTimeout(job.timer);
    if(job.attempts>=3){failSend('尚未收到确认，可以重试');return}
    job.attempts++;
    send(channel,{type:'post',text:job.draft.trim(),teamCode:job.code,nonce:job.nonce});
    job.timer=setTimeout(()=>{
      if(pending!==job)return;
      if(connected())transmit();else failSend('连接已中断，重连后可重试');
    },6500);
  }
  function submit(){
    const draft=$('chatInput').value,text=draft.trim();
    if(!online()||pending||!text||validation(text))return;
    notice();
    if(connected()){
      const nonce=retry?.draft===draft&&retry.code===asCode?retry.nonce:randomID();
      retry=null;pending={draft,nonce,code:asCode,attempts:0};
      transmit();
    }else{
      const id=++sequence;
      pending={id,draft,target:count(),timer:setTimeout(()=>{
        pending=null;notice('未收到服务端确认，请先核对再重发');compose();
      },6500)};
      send(attempt.ws,{type:'chat',chatID:id,text,teamCode:asCode});
    }
    compose();$('chatInput').focus();
  }
  function voiceEnded(){
    if(pending&&!pending.nonce){clearTimeout(pending.timer);pending=null}
  }
  function init(){
    fileTransfer.init(m=>send(channel,m),latest);
    historySocket=socket('history');
    historySocket.onmessage=historyReply;
    historySocket.onclose=disconnectHistory;
    $('name').addEventListener('input',()=>reconnect(450));
    $('remember').addEventListener('change',()=>{
      if($('remember').checked&&connected())send(ctrl,{type:'rememberText',invite:room});
    });
    $('chatReconnect').onclick=()=>reconnect();
    window.addEventListener('online',()=>{if(!connected())reconnect()});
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
      const current=room;
      if(!current||(!connected()&&!attempt?.live))return;
      try{
        await navigator.clipboard.writeText(current);
        if(current===room)hint('已复制房间邀请码，请仅私发给可信队友');
      }catch{
        if(current===room)hint('复制失败，请从 invite.txt 中复制房间邀请码',true);
      }
    };
    $('soundTab').onclick=()=>tab(false);
    $('chatTab').onclick=()=>tab(true);
    $('chatLatest').onclick=latest;
    $('chatList').onscroll=()=>{if(reading()&&bottom())clearUnread()};
    document.addEventListener('visibilitychange',()=>{if(reading()&&bottom())clearUnread()});
    $('teamCode').onclick=()=>{asCode=!asCode;notice();compose();$('chatInput').focus()};
    $('chatSend').onclick=submit;
    $('chatInput').oninput=()=>{notice();compose()};
    $('chatInput').onkeydown=e=>{
      if(e.isComposing||e.keyCode===229)return;
      if(e.key==='Escape'){$('chatInput').blur();return}
      if(e.key==='Enter'&&!e.shiftKey){e.preventDefault();if(!e.repeat)submit()}
    };
    $('chatInput').onfocus=$('chatInput').onblur=()=>syncMic();
    window.addEventListener('focus',()=>{if(visible){syncMic();if(bottom())clearUnread()}});
    window.addEventListener('blur',()=>{if(visible)syncMic()});
  }
  return {init,voiceEnded,receive,render,typing,selectRoom,trayPrefix,shutdown};
})();
