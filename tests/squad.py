"""Linux loopback test with five clients and distinct fake microphones."""
from contextlib import ExitStack
from pathlib import Path
import math, os, struct, subprocess as sp, tempfile, time, wave
from playwright.sync_api import sync_playwright

root=Path(__file__).resolve().parents[1]
tones={'小北':440,'阿橘':660,'月白':880,'小蓝':1100,'新月':1320}
errors=[]

def start(exe,port=None):
    proc=sp.Popen([exe,'-stats'],env=dict(os.environ,DUO_TEST_PORT=str(port),GOMAXPROCS='1',GOMEMLIMIT='64MiB'),
                  stdin=sp.PIPE,stdout=sp.PIPE,text=True)
    stack.callback(lambda: (proc.kill(),proc.wait()) if proc.poll() is None else None)
    return proc

def wait(page,expression,seconds=12):
    until=time.monotonic()+seconds
    while time.monotonic()<until:
        if page.evaluate(expression):return
        time.sleep(.1)
    raise AssertionError((expression,page.evaluate("[session!=null,$('message').textContent,peers,attempt?.pc.connectionState,attempt?.tracks.length]")))

def player(name,i):
    tone=tones[name]
    wav=tmp/f'{tone}.wav'
    with wave.open(str(wav),'wb') as f:
        f.setparams((1,2,48000,0,'NONE','NONE'))
        f.writeframes(b''.join(struct.pack('<h',int(9500*math.sin(2*math.pi*tone*j/48000))) for j in range(48000)))
    client=start(tmp/'client',49200+i)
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
        wait(page,f"attempt?.live && $('count').textContent==='{len(group)} / 4'")
        assert page.evaluate("outputs.slice(capacity-1).every(el=>el.srcObject===null)")
        for _ in range(55):
            readings=page.evaluate("""()=>outputs.slice(0,capacity-1).map((el,i)=>{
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
                if all(abs(got.get(k,-100)-v)<35 for k,v in expect.items()) and not got.get('',0) and name not in got:
                    break
            time.sleep(.10)
        else:raise AssertionError((name,expect,readings,errors))
        print(name,readings)

def join(page):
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
    old=os.getenv('DUO_SERVER_110')
    if old:
        import shutil
        shutil.copy(old,tmp/'server')
    server=start(tmp/'server')
    server.stdin.write('127.0.0.1\n');server.stdin.flush()
    for _ in range(150):
        if (tmp/'invite.txt').exists():break
        time.sleep(.02)
    invite=(tmp/'invite.txt').read_text().strip()
    group={name:player(name,i) for i,name in enumerate(tones)}
    a,b,c,d,e=group.values()
    group.pop('新月')
    b.click('#me .portrait')
    assert not b.is_checked('#shareAvatar')
    b.click('#cats button:nth-child(3)')
    b.check('#shareAvatar');b.click('#saveProfile')
    with a.context.expect_page() as opened:
        a.click('#gear')
    config=opened.value
    config.set_viewport_size({'width':690,'height':575})
    config.click('[data-pane="general"]')
    for theme in ['dark','light']:
        config.check('input[value="'+theme+'"]')
        for accent in ['mint','amber','rose','blue','iris']:
            config.check('input[value="'+accent+'"]')
            wait(a,f"document.documentElement.dataset.accent==='{accent}' && document.documentElement.dataset.theme==='{theme}'")
    if os.getenv('PREVIEW'):config.screenshot(path='/tmp/general150.png',full_page=True)
    config.click('[data-pane="game"]')
    config.select_option('#overlayKey','AM')
    assert config.input_value('#overlayKey')=='AO'
    config.select_option('#corner','bl')
    config.fill('#opacity','75')
    config.check('#horizontal')
    a.evaluate("""()=>{
        window.rings=new Set();
        window.faces=new Map();
        const original=HTMLCanvasElement.prototype.toBlob;
        HTMLCanvasElement.prototype.toBlob=function(...args){
            window.lastPreview=this.toDataURL();
            if(previewTimer && this.width===72 && currentSpeaker){
                // Compare face pixels independently of the pulsing outer ring.
                const id=currentSpeaker[0];
                const pixels=this.getContext('2d').getImageData(24,24,24,24).data;
                faces.set(id,pixels.join(','));
                if(id===1)rings.add(lastPreview);
            }
            return original.apply(this,args);
        };
    }""")
    with a.expect_response(lambda r:r.url.endswith('/overlay')) as preview:
        config.click('#previewOverlay')
    assert preview.value.status==204
    frame=preview.value.request
    import base64
    png=base64.b64decode(a.evaluate("lastPreview.split(',')[1]"))
    assert frame.headers['x-corner']=='bl' and png.startswith(b'\x89PNG')
    if os.getenv('PREVIEW'):
        config.screenshot(path='/tmp/game150.png',full_page=True)
        Path('/tmp/overlay150.png').write_bytes(png)
    assert 'x-preview' not in frame.headers
    assert '移入自动解锁' in config.inner_text('.dragTip')
    assert config.evaluate("$('customPosition').disabled")
    config.click('[data-style="compact"]')
    wait(a,"prefs.overlayMode==='compact'&&currentSpeaker?.[0]===0")
    assert config.is_hidden('#layoutChoice')
    wait(a,"faces.size===2&&rings.size>=3")
    assert a.evaluate("faces.get(0)!==faces.get(1)")
    png1,png2=[base64.b64decode(s.split(',')[1]) for s in a.evaluate("[[...rings][0],[...rings][2]]")]
    assert struct.unpack('>II',png1[16:24])==(72,72)
    assert png1!=png2
    if os.getenv('PREVIEW'):
        config.screenshot(path='/tmp/game152.png',full_page=True)
        Path('/tmp/compact152.png').write_bytes(png1)
        Path('/tmp/glow152.png').write_bytes(png2)
    with a.expect_response(lambda r:r.url.endswith('/overlay') and r.request.headers.get('x-corner')=='6400,3100'):
        a.evaluate("saveOverlayPosition('6400,3100')")
    wait(config,"$('corner').value==='custom'&&!$('customPosition').disabled")
    config.select_option('#corner','tl')
    wait(a,"prefs.corner==='tl'")
    config.select_option('#corner','custom')
    wait(a,"prefs.corner==='custom'&&localStorage.overlayPosition==='6400,3100'")
    config.click('#previewOverlay')
    wait(a,"overlayKey===''&&!painting",5)
    config.click('#previewOverlay')
    wait(a,"!!previewTimer")
    wait(a,"overlayKey===''&&!painting",15)
    print('PASS animated compact portrait, speaker handoff, saved position, preview toggle')
    config.reload()
    config.click('[data-pane="game"]')
    assert config.input_value('#corner')=='custom'
    assert config.get_attribute('[data-style="compact"]','aria-pressed')=='true'
    config.check('#overlay')
    print('PASS 10 color combinations, overlay preview, position, conflict and timeout')
    for page in group.values():
        page.click('#squad')
        join(page)
    verify(group)
    print('PASS all twelve audio paths')
    wait(a,"!!overlayKey&&prefs.overlay&&currentSpeaker?.[2]")
    # Leave only one remote talker and then hand over to the next one.
    a.click('#mute');c.click('#mute');d.click('#mute')
    wait(a,"currentSpeaker?.[0]===1&&currentSpeaker[2]")
    c.click('#mute')
    wait(a,"seats[1].el.classList.contains('speaking')")
    a.wait_for_timeout(350)
    assert a.evaluate("currentSpeaker[0]===1")
    b.click('#mute')
    wait(a,"currentSpeaker?.[0]===2&&currentSpeaker[2]")
    c.click('#mute')
    wait(a,"currentSpeaker?.[0]===2&&!currentSpeaker[2]")
    config.check('#onlySpeaking')
    wait(a,"overlayKey===''")
    config.uncheck('#onlySpeaking')
    for page in group.values():page.click('#mute')
    config.click('[data-style="full"]')
    wait(a,"prefs.overlayMode==='full'&&!!overlayKey&&!painting")
    assert config.is_visible('#layoutChoice')
    verify(group)
    print('PASS four-player handoff, overlapping voices, silence and full layout')
    assert a.evaluate("attempt.profiles") == (not old)
    if not old:
        for listener in (a,c,d):wait(listener,"peers.some(p=>p.name==='阿橘'&&p.avatar==='cat2')")
    else:
        assert a.evaluate("peers.every(p=>!p.avatar)")
    b.click('#me .portrait')
    b.set_input_files('#avatarFile',{'name':'test.png','mimeType':'image/png','buffer':png})
    wait(b,"draft.startsWith('data:image/jpeg;base64,')&&draft.length<=8192")
    b.click('#saveProfile')
    if not old:
        wait(a,"peers[0].avatar?.startsWith('data:image/jpeg;base64,')")
        wait(a,"portraits[1].image.naturalWidth===96")
    a.click('#other .portrait')
    a.fill('#personal','40')
    assert a.evaluate("Math.abs(audio.volume-.34)<.001&&outputs[1].volume===.85&&outputs[2].volume===.85")
    a.click('#silence')
    assert a.evaluate("audio.muted&&!outputs[1].muted&&!outputs[2].muted")
    b.click('#mute');wait(a,"peers[0].muted&&audio.muted")
    b.click('#mute');wait(a,"!peers[0].muted&&audio.muted&&peers[0].level===40")
    a.click('#normal');a.click('#closeMix')
    assert a.evaluate("outputs.every(el=>el.volume===.85&&!el.muted)")
    b.click('#me .portrait');b.uncheck('#shareAvatar');b.click('#saveProfile')
    wait(a,"!peers[0].avatar")
    config.check('#onlySpeaking');wait(a,"prefs.onlySpeaking")
    config.uncheck('#overlay');wait(a,"overlayKey===''&&!painting")
    print('PASS avatar, personal gain and mute across roster refresh, overlay off')
    if os.getenv('PREVIEW'):a.screenshot(path='/tmp/squad14.png')
    e.click('#join');wait(e,"!session&&$('message').textContent===errors.room4")
    e.click('#squad');e.click('#join');wait(e,"!session&&$('message').textContent===errors.full")
    print('PASS room mismatch and fifth player blocked')
    def ticks():
        return sum(map(int,Path(f'/proc/{server.pid}/stat').read_text().split()[13:15]))
    cpu=ticks()
    before=time.monotonic()
    time.sleep(12)
    print('server CPU % one core',round((ticks()-cpu)*100/os.sysconf("SC_CLK_TCK")/(time.monotonic()-before),2))
    print('server RSS', next(x for x in Path(f'/proc/{server.pid}/status').read_text().splitlines() if x.startswith('VmRSS')))
    b.click('#mute')
    wait(a,"peers.some(p=>p?.name==='阿橘'&&p.muted)")
    verify(group,'阿橘')
    b.click('#mute')
    a.click('#deafen');assert a.evaluate("outputs.every(el=>el.muted)")
    a.click('#deafen');a.fill('#volume','40');assert a.evaluate('outputs.every(el=>!el.muted&&el.volume===.4)')
    verify(group)
    print('PASS mute isolation and all outputs')
    b.click('#ptt')
    wait(b,"watch==='F8'")
    verify(group,'阿橘')
    b.click('#free');verify(group)
    print('PASS squad PTT release and free mode')
    a.click('#other .portrait');a.fill('#personal','30');a.click('#silence')
    leave(b);group.pop('阿橘')
    wait(a,"!$('mixer').open")
    verify(group)
    join(e);group['新月']=e
    verify(group)
    assert a.evaluate("peers[0].name==='新月'&&peers[0].level===100&&!audio.muted&&!peers[0].avatar")
    print('PASS stable stream assignment after replacement')
    server.kill();server.wait()
    wait(a,'session&&!attempt')
    server=start(tmp/'server')
    for page in group.values():wait(page,"attempt?.live&&peers.filter(Boolean).length===3",25)
    verify(group)
    print('PASS reconnect after server restart')
    for page in group.values():leave(page)
    time.sleep(.35)
    a.click('#duo');join(a)
    b.click('#join');wait(b,"!session&&$('message').textContent===errors.room2")
    leave(a)
    assert not errors,errors
    print('PASS switch back to two and protect capacity')
