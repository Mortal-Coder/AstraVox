'use strict';
// Room choices shared by the main window and auto-join. Server negotiation
// still decides the actual capacity for each connection.
const ROOM_MODES=Object.freeze({
  2:Object.freeze({capacity:2,label:'双人',bitrate:32000,minServer:'1.0',
    hint:'与队友选择双人，使用同一份邀请码即可通话。'}),
  4:Object.freeze({capacity:4,label:'四人',bitrate:20000,minServer:'1.1.0',
    hint:'四人模式需要服务端 1.1.0 或以上。请队友也选择四人，使用相同邀请码。'}),
  5:Object.freeze({capacity:5,label:'五人',bitrate:16000,minServer:'1.4.0',
    hint:'五人模式需要服务端 1.4.0 或以上。请所有队友升级到 1.6.0 并选择五人，使用相同邀请码。'})
});
const MODE_BUTTONS=[['duo',2],['squad',4],['five',5]];
function roomMode(capacity){return ROOM_MODES[Number(capacity)]||null}
function savedCapacity(value){return roomMode(value)?Number(value):2}
function roomError(capacity){
  const label=roomMode(capacity)?.label||capacity+'人';
  return '当前为'+label+'房，请切换'+label+'。改成其他人数需要全部离房后重新加入。';
}
