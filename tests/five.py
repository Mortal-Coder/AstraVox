"""Linux loopback test with five active clients and a sixth admission check."""
from contextlib import ExitStack
from pathlib import Path
import math, os, secrets, struct, subprocess as sp, tempfile, time, wave
from playwright.sync_api import sync_playwright

root=Path(__file__).resolve().parents[1]
tones={'小北':440,'阿橘':660,'月白':880,'小蓝':1100,'新月':1320,'第六人':1540}
errors=[]
history_key=secrets.token_hex(32)

def start(exe,port=None):
    env=dict(os.environ,GOMAXPROCS='1',GOMEMLIMIT='64MiB')
    if port is not None:
        env.update(DUO_TEST_PORT=str(port),DUO_TEST_CHAT_DIR=str(tmp/'chat'),DUO_TEST_CHAT_KEY=history_key)
    proc=sp.Popen([exe,'-stats'],env=env,stdin=sp.PIPE,stdout=sp.PIPE,text=True)
    stack.callback(lambda: (proc.kill(),proc.wait()) if proc.poll() is None else None)
    return proc

def wait(page,expression,seconds=12):
    until=time.monotonic()+seconds
    while time.monotonic()<until:
        if page.evaluate(expression):return
        time.sleep(.1)
    raise AssertionError((expression,page.evaluate("[session!=null,$('message').textContent,peers,attempt?.pc.connectionState,attempt?.tracks.length,capacity]")))

def player(name,i):
    tone=tones[name]
    wav=tmp/f'{tone}.wav'
    with wave.open(str(wav),'wb') as f:
        f.setparams((1,2,48000,0,'NONE','NONE'))
        f.writeframes(b''.join(struct.pack('<h',int(9500*math.sin(2*math.pi*tone*j/48000))) for j in range(48000)))
    client=start(tmp/'client',49300+i)
    browser=pw.chromium.launch(executable_path=os.getenv('CHROMIUM','/usr/bin/chromium'),args=[
        '--allow-loopback-in-peer-connection','--force-webrtc-ip-handling-policy=default_public_interface_only',
        '--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream',
        '--use-file-for-fake-audio-capture='+str(wav),'--autoplay-policy=no-user-gesture-required'])
    page=browser.new_page(viewport={'width':970,'height':746},locale='zh-CN')
    page.on('pageerror',lambda e:errors.append(str(e)))
    page.goto(client.stdout.readline().strip())
    wait(page,'ready')
    assert page.inner_text('#count')=='0 / 2'
    for effect in ['noiseSuppression','echoCancellation','autoGainControl']:
        page.uncheck('#'+effect)
    page.fill('#name',name)
    page.fill('#invite',invite)
    return page

def verify(group,muted=None):
    for name,page in group.items():
        expect={k:(0 if k==muted else tones[k]) for k in group if k!=name}
        wait(page,f"attempt?.live && $('count').textContent==='{len(group)} / 5'")
        for _ in range(65):
            readings=page.evaluate("""()=>outputs.map((el,i)=>{
              const meter=attempt.tracks[i]?.meter;
              if(!meter||!el.srcObject||el.paused)return null;
              meter.smoothingTimeConstant=0;
              const bins=new Float32Array(meter.frequencyBinCount);
              meter.getFloatFrequencyData(bins);
              const max=Math.max(...bins);
              return [peers[i]?.name||'',max < -50 ? 0 : Math.round(bins.indexOf(max)*48000/meter.fftSize)];
            })""")
            if all(readings):
                got=dict(readings)
                if name not in got and not got.get('',0) and all(k in got and abs(got[k]-v)<35 for k,v in expect.items()):
                    break
            time.sleep(.10)
        else:raise AssertionError((name,expect,readings,errors))
        print(name,readings)

def join(page,mode='five'):
    page.click('#'+mode)
    page.click('#join')
    wait(page,'!!attempt?.live')
    assert page.is_disabled('#duo') and page.is_disabled('#squad') and page.is_disabled('#five')

def leave(page):
    page.click('#join')
    wait(page,'!session&&outputs.every(el=>el.srcObject===null)')

with tempfile.TemporaryDirectory() as folder, ExitStack() as stack, sync_playwright() as pw:
    tmp=Path(folder)
    for exe in ('server','client'):
        sp.run(['go','build','-buildvcs=false','-trimpath','-o',tmp/exe,'./cmd/'+exe],cwd=root,check=True)
    server=start(tmp/'server')
    server.stdin.write('127.0.0.1\n');server.stdin.flush()
    for _ in range(150):
        if (tmp/'invite.txt').exists():break
        time.sleep(.02)
    invite=(tmp/'invite.txt').read_text().strip()
    group={name:player(name,i) for i,name in enumerate(list(tones)[:5])}
    a,b,c,d,e=group.values()
    a.click('#five')
    a.check('#remember')
    assert a.evaluate("capacity===5 && !$('fifth').hidden && seats.length===4 && outputs.length===4 && portraits.length===5")
    assert a.get_attribute('#five','aria-pressed')=='true'
    assert a.inner_text('#count')=='0 / 5' and '1.4.0' in a.inner_text('#message')
    for page in group.values():join(page)
    wait(a,"attempt.chatPeers===4")
    a.click('#chatTab')
    for page in group.values():wait(page,"$('chatInfo').classList.contains('online')")
    a.fill('#chatInput','五排 00023')
    a.press('#chatInput','Enter')
    for page in group.values():
        wait(page,"document.querySelector('.chatText')?.textContent==='五排 00023'")
    a.click('#soundTab')
    for page in (b,c,d,e):
        page.click('#chatTab')
        page.click('#soundTab')
    print('PASS five-way chat')
    wait(a,"localStorage.lastCapacity==='5'")
    assert a.evaluate("[savedCapacity('2'),savedCapacity('4'),savedCapacity('5'),savedCapacity('x')].join(',')")=='2,4,5,2'
    verify(group)
    assert '16 kbps' in a.inner_text('#message')
    assert a.evaluate("attempt.pc.getSenders()[0].getParameters().encodings[0].maxBitrate")==16000
    print('PASS five seats, saved capacity, 16 kbps and all twenty audio paths')

    b.click('#me .portrait')
    b.click('#cats button:nth-child(5)')
    b.check('#shareAvatar');b.click('#saveProfile')
    for listener in (a,c,d,e):
        wait(listener,"peers.some(p=>p?.name==='阿橘'&&p.avatar==='cat4')")
    assert a.evaluate("cats.length===5&&avatarURL('cat4',0)===cats[4]")
    print('PASS fifth preset shared to every teammate')

    a.click('#fifth .portrait')
    a.fill('#personal','40')
    assert a.evaluate("Math.abs(outputs[3].volume-.34)<.001&&outputs[0].volume===.85&&outputs[1].volume===.85&&outputs[2].volume===.85")
    a.click('#silence')
    assert a.evaluate("outputs[3].muted&&!outputs[0].muted&&!outputs[1].muted&&!outputs[2].muted")
    a.click('#normal');a.click('#closeMix')
    assert a.evaluate("outputs.every(el=>el.volume===.85&&!el.muted)")
    b.click('#mute');wait(a,"peers[0].muted")
    verify(group,'阿橘')
    b.click('#mute');wait(a,"!peers[0].muted")
    verify(group)
    print('PASS fourth remote output, personal gain and mute isolation')

    a.evaluate("""()=>{
        window.frames=[];
        const original=HTMLCanvasElement.prototype.toBlob;
        HTMLCanvasElement.prototype.toBlob=function(...args){
            window.frames.push({w:this.width,h:this.height});
            return original.apply(this,args);
        };
        prefs.overlay=true;prefs.overlayMode='full';prefs.horizontal=true;
        prefs.onlySpeaking=false;prefs.scale=100;prefs.opacity=100;prefs.corner='tr';
        drawOverlay(true);
    }""")
    wait(a,"!!overlayKey&&!painting&&frames.length>0")
    assert a.evaluate("JSON.parse(overlayKey)[3].map(row=>row[0]).join(',')")=='0,1,2,3,4'
    a.evaluate("prefs.horizontal=false;drawOverlay(true)")
    wait(a,"frames.length>1&&!painting")
    assert a.evaluate("frames.at(-1).h>frames.at(-1).w")
    for page in (a,b,c,d):page.click('#mute')
    a.evaluate("prefs.overlayMode='compact';drawOverlay(true)")
    wait(a,"currentSpeaker?.[0]===4&&currentSpeaker?.[2]")
    assert a.evaluate("JSON.parse(overlayKey)[0]===true&&JSON.parse(overlayKey)[3][0][0]===4")
    for page in (a,b,c,d):page.click('#mute')
    a.evaluate("prefs.overlay=false;drawOverlay(true)")
    wait(a,"overlayKey===''&&!painting")
    print('PASS five-card full overlay and compact handoff to the fifth portrait')

    f=player('第六人',5)
    f.click('#five');f.click('#join')
    wait(f,"!session&&$('message').textContent===errors.full")
    f.click('#squad');f.click('#join')
    wait(f,"!session&&$('message').textContent===errors.room5")
    print('PASS sixth player blocked and wrong capacity reports room5')

    leave(b);group.pop('阿橘')
    wait(a,"!peers[0]&&peers[3]?.name==='新月'")
    verify(group)
    join(f);group['第六人']=f
    wait(a,"peers[0]?.name==='第六人'&&peers[3]?.name==='新月'")
    verify(group)
    print('PASS stable stream assignment after middle-seat replacement')

    server.kill();server.wait()
    wait(a,'session&&!attempt')
    server=start(tmp/'server')
    for page in group.values():wait(page,"attempt?.live&&peers.filter(Boolean).length===4",25)
    verify(group)
    for page in group.values():
        wait(page, "!$('clearChat').disabled")
        wait(page,"$('chatInfo').classList.contains('online')")
        assert page.locator('.chatText').all_text_contents()==['五排 00023']
        assert page.is_hidden('#chatBadge')
    print('PASS reconnect with local history, no duplicates and new-player catch-up')

    for page in group.values():leave(page)
    time.sleep(.35)
    join(a,'squad')
    c.click('#join');wait(c,"!session&&$('message').textContent===errors.room4")
    leave(a)
    join(a,'duo')
    wait(a,"$('count').textContent==='1 / 2'")
    leave(a)
    assert not errors,errors
    print('PASS empty room switches back to four and two')
