"""Linux harness. Run from project root with Go, Chromium and Python Playwright."""
import os, tempfile, subprocess as sp, wave, math, struct, time, sys, pathlib
from playwright.sync_api import sync_playwright
from contextlib import ExitStack
root = pathlib.Path(__file__).resolve().parents[1]
tmp = tempfile.TemporaryDirectory()
d=pathlib.Path(tmp.name)
os.environ["GOFLAGS"]="-buildvcs=false"
for exe in ["server","client"]:
    if exe=='server' and os.environ.get('DUO_OLD_SERVER'):
        import shutil
        shutil.copy(os.environ['DUO_OLD_SERVER'],d/exe)
        continue
    sp.run(["go","build","-trimpath","-o",d/exe,"./cmd/"+exe],cwd=root,check=True)
stack=ExitStack()
def start(exe,port=None):
    p=sp.Popen([d/exe,'-stats'],env=dict(os.environ,DUO_TEST_PORT=str(port),GOMAXPROCS="1",GOMEMLIMIT="64MiB"),stdin=sp.PIPE,stdout=sp.PIPE,text=True)
    stack.callback(lambda: (p.kill(),p.wait()) if p.poll() is None else None)
    if exe=="server":
        p.stdin.write('127.0.0.1\n');p.stdin.flush()
        for _ in range(100):
            if (d/'invite.txt').exists():break
            time.sleep(.02)
        time.sleep(.15)
    return p

clients={}
def browser(freq,port):
    with wave.open(str(d/f'{freq}.wav'),'wb') as f:
        f.setparams((1,2,48000,0,'NONE','NONE'))
        f.writeframes(b''.join(struct.pack('<h',int(12500*math.sin(2*math.pi*freq*i/48000))) for i in range(48000*2)))
    p=start(os.environ.get('DUO_LEGACY','client') if freq==880 else 'client',port)
    clients[port]=p
    b=pw.chromium.launch(executable_path=os.environ.get('CHROMIUM','/usr/bin/chromium'),args=['--allow-loopback-in-peer-connection','--force-webrtc-ip-handling-policy=default_public_interface_only','--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream','--use-file-for-fake-audio-capture='+str(d/f'{freq}.wav'),'--autoplay-policy=no-user-gesture-required'])
    page=b.new_page(viewport={'width':960,'height':710},locale='zh-CN')
    page.on('pageerror',lambda e:print('ERROR',freq,e))
    page.on('console',lambda m:print('console',freq,m.text[:180]) if m.type=='error' else None)
    page.goto(p.stdout.readline().strip())
    wait(page,'ready')
    page.fill('#name',{440:'小北',880:'阿橘',660:'访客'}[freq])
    page.fill('#invite',invite)
    return page

def wait(page,expr,arg=None,timeout=7500):
    until=time.monotonic()+timeout/1000
    while time.monotonic()<until:
        if page.evaluate(expr,arg):return
        time.sleep(.1)
    raise AssertionError((expr,report(page)))
def report(page):
    return page.evaluate("""async()=>[status?.name,document.querySelector('#status').textContent, $('message').textContent,attempt?.pc.connectionState, attempt?.pc.remoteDescription?.sdp.match(/a=candidate:.*/g), level(media?.meter), level((attempt?.tracks?.[0]?.meter||attempt?.meter)), (await attempt?.pc.getStats())? [...(await attempt.pc.getStats()).values()].filter(x=>x.type.endsWith('bound-rtp')).map(x=>[x.type,x.bytesSent,x.bytesReceived,x.packetsReceived]):0]""")
def freq(page,local=False):
    return page.evaluate("""async local=>{
      const node=local?media?.meter:(attempt?.tracks?.[0]?.meter||attempt?.meter);
      if(!node)return -1;
      const arr=new Float32Array(node.frequencyBinCount);
      node.smoothingTimeConstant=0;
      node.getFloatFrequencyData(arr);
      const peak=Math.max(...arr);
      return peak< -55?0:Math.round(arr.indexOf(peak)*48000/node.fftSize)
    }""",local)
def matches(page,expected):
    for _ in range(24):
        f=freq(page)
        if abs(f-expected)<35:return
        time.sleep(.15)
    raise AssertionError((f,expected,report(page)))
def click(page):
    page.click('#join')
def checkerr(page,code):
    wait(page,"code=>!session&&$('message').textContent===errors[code]",arg=code,timeout=5000)

with stack, sync_playwright() as pw:
    server=start('server')
    invite=(d/'invite.txt').read_text().strip()
    a=browser(440,49182);b=browser(880,49183)
    if os.environ.get("PREVIEW"):a.screenshot(path='../idle.png')
    a.click('#test')
    wait(a,'testing && !acquiring')
    print("mic",a.evaluate("effects.map(id=>[id,media.raw.getAudioTracks()[0].getSettings()[id]])"))
    assert a.evaluate("effects.every(id=>media.raw.getAudioTracks()[0].getSettings()[id])")
    a.wait_for_timeout(350)
    assert a.evaluate('level(media.meter)>.001&&audio.srcObject===null')
    with a.context.expect_page() as config_window:
        a.click('#gear')
    config=config_window.value
    config.on('pageerror',lambda e:print('SETTINGS ERROR',e))
    config.wait_for_selector('#threshold')
    wait(config,"pttKey==='F8'")
    config.click('[data-pane="general"]')
    config.check('input[value="light"]')
    wait(a,"document.documentElement.dataset.theme==='light'")
    assert a.evaluate("localStorage.astraTheme==='light'")
    a.click('#themeToggle')
    wait(config,"document.documentElement.dataset.theme==='dark'")
    assert config.is_checked('input[value="dark"]')
    assert a.evaluate('testing && !session')
    config.click('[data-pane="sound"]')
    print('PASS theme sync during microphone test')
    a.click('#ear')
    wait(a,"ear && !$('earAudio').paused && $('earAudio').srcObject===media.monitor.stream")
    config.fill('#earLevel','26')
    wait(a,"$('earAudio').volume===.26")
    assert a.evaluate("!session&&!attempt")
    if os.environ.get('PREVIEW'):config.screenshot(path='../settings.png')
    config.click('[data-pane="keys"]')
    config.select_option('#muteKey','SJ')
    wait(a,"prefs.muteKey==='SJ' && $('shortcut').innerText.includes('Shift')")
    config.select_option('#deafKey','SJ')
    assert config.input_value('#deafKey')=='AL'
    config.click('[data-pane="alerts"]');config.click('#play')
    wait(a,"chimes?.state==='running'")
    config.click('[data-pane="general"]')
    config.uncheck('#closeTray');wait(a,"!prefs.closeTray")
    config.check('#closeTray')
    config.click('[data-pane="sound"]')
    a.click('#test')
    assert a.evaluate("!ear&&!$('earAudio').srcObject")
    a.check('#remember')
    print('PASS settings, monitor isolation and teardown, key collision, chime')
    for page in [a,b]:
        for id in ['noiseSuppression','autoGainControl','echoCancellation']:
            page.uncheck('#'+id)
        click(page)
    time.sleep(2)
    print(report(a),report(b))
    if os.environ.get("PREVIEW"):a.screenshot(path='../live.png')
    matches(a,880);matches(b,440)
    print('PASS full duplex',freq(a),freq(b))
    c=browser(660,49184);click(c);checkerr(c,'full')
    print('PASS third seat denied')
    for idx,code in [(2,'pin'),(3,'denied')]:
        fields=invite.split('/')
        fields[idx]=('A' if fields[idx][0]!='A' else 'B')+fields[idx][1:]
        c.fill('#invite','/'.join(fields));click(c);checkerr(c,code)
    print('PASS wrong cert and secret rejected')
    a.click('#mute');wait(b,"typeof peers==='undefined'?peerMuted:peers[0]?.muted")
    time.sleep(.6);matches(b,0);matches(a,880)
    a.click('#mute');matches(b,440)
    a.fill('#gain','0');time.sleep(.6);matches(b,0)
    a.fill('#gain','100');matches(b,440)
    b.click('#deafen');assert b.evaluate("audio.muted");b.click('#deafen')
    b.fill('#volume','40');assert b.evaluate("audio.volume===.4")
    print('PASS mute, gain, deafen, output volume')
    click(b);wait(a,"!hasPeer()")
    click(b);wait(a,"hasPeer()");matches(a,880);matches(b,440)
    print('PASS rejoin')
    for effect in ['echoCancellation','noiseSuppression','autoGainControl']:
        print('switch',effect);a.check('#'+effect)
        wait(a,"id=>!acquiring&&media.raw?.getAudioTracks()[0].getSettings()[id]===true",effect)
        a.uncheck('#'+effect)
        wait(a,"id=>!acquiring&&media.raw?.getAudioTracks()[0].getSettings()[id]===false",effect)
    matches(a,880);matches(b,440)
    print('PASS live FX switches')
    def key(k):
        clients[49182].stdin.write(str(k)+'\n')
        clients[49182].stdin.flush()
    a.click('#smart')
    wait(a,"smart&&media.gate?.open")
    matches(b,440)
    a.fill('#gain','10')
    config.fill('#threshold','-20')
    wait(a,"!media.gate.open");time.sleep(.32);matches(b,0)
    config.fill('#threshold','-55')
    wait(a,"media.gate.open");matches(b,440)
    config.fill('#hold','800')
    wait(a,"prefs.hold===800")
    config.fill('#threshold','-20')
    a.wait_for_timeout(300)
    assert a.evaluate('media.gate.open')
    wait(a,"!media.gate.open")
    print('PASS real gated audio, threshold and release time')
    a.fill('#gain','100');a.click('#free')
    config.fill('#threshold','-40');config.fill('#hold','350')
    key(6);wait(a,"duck&&Math.abs(audio.volume-.085)<.002");matches(b,440)
    key(0);wait(a,"!duck&&audio.volume===.85")
    print('PASS duck key, restore, outgoing voice unaffected')
    config.click('[data-pane="general"]');config.check('#automatic')
    wait(a,"prefs.automatic")
    with config.expect_event('close'):
        config.evaluate("()=>{setTimeout(()=>document.getElementById('done').click(),80)}")
    a.click('#ptt');wait(a,"watch==='F8'");wait(b,"typeof peers==='undefined'?peerMuted:peers[0]?.muted");time.sleep(.45)
    matches(b,0);matches(a,880)
    key(119);wait(a,"held");matches(b,440);time.sleep(.75);matches(b,440)
    key(0);wait(a,"!held");wait(b,"typeof peers==='undefined'?peerMuted:peers[0]?.muted");time.sleep(.5);matches(b,0)
    if os.environ.get("PREVIEW"):a.screenshot(path='../ptt.png')
    key(5);time.sleep(.1);a.select_option('#binding','Mouse4')
    wait(a,"watch==='Mouse4'");time.sleep(.35);matches(b,0)
    key(0);time.sleep(.12);key(5);wait(a,"held");matches(b,440)
    key(999);wait(a,"muted&&!held");time.sleep(.5);matches(b,0)
    key(999);wait(a,"!muted&&!held");time.sleep(.35);matches(b,0)
    key(0);time.sleep(.12);key(5);wait(a,"held");matches(b,440)
    key(0);wait(a,"!held");a.click('#free');matches(b,440)
    key(998);wait(a,"audio.muted");key(998);wait(a,"!audio.muted")
    print('PASS PTT hold/release, key change, manual mute priority, free mode and tray controls')
    a.click('#ptt');wait(a,"watch==='Mouse4'")
    time.sleep(.15)
    a.evaluate("pressEvent({type:'down',code:String(revision),name:String(Date.now())})")
    wait(a,"held");wait(a,"!held");time.sleep(.5);matches(b,0)
    print('PASS key heartbeat expiration')
    key(5);wait(a,"held");matches(b,440)
    server.kill();server.wait();wait(a,"session&&!attempt")
    server=start('server')
    wait(a,"!!attempt?.live&&hasPeer()",timeout=20000)
    wait(a,"watch==='Mouse4'");time.sleep(.4)
    matches(a,880);matches(b,0)
    key(0);time.sleep(.1);key(5);wait(a,"held");matches(b,440)
    key(0);a.click('#free');matches(b,440);print('PASS restart and rearm')
    a.evaluate("()=>{window.beforeBurst=attempt;for(let i=0;i<51;i++)toggleMute()}")
    wait(b,"typeof peers==='undefined'?peerMuted:peers[0]?.muted");time.sleep(.45);matches(b,0)
    a.click('#mute');matches(b,440)
    assert a.evaluate('attempt===window.beforeBurst&&attempt.live')
    print('PASS rapid mute coalescing')
    before=a.evaluate("attempt.pc.getStats().then(s=>[...s.values()].find(r=>r.type==='inbound-rtp'))")
    measure=lambda: int(pathlib.Path('/proc/net/dev').read_text().split('lo:')[1].split()[0])
    def ticks():
        return sum(map(int,pathlib.Path('/proc/%s/stat'%server.pid).read_text().split()[13:15]))
    cpu=ticks()
    base=measure();t=time.monotonic();time.sleep(16)
    print("server CPU % one core",round((ticks()-cpu)*100/os.sysconf("SC_CLK_TCK")/(time.monotonic()-t),2))
    print('loopback total kbit/s',round((measure()-base)*.008/(time.monotonic()-t),1))
    after=a.evaluate("attempt.pc.getStats().then(s=>[...s.values()].find(r=>r.type==='inbound-rtp'))")
    print('one stream payload kbit/s',round((after['bytesReceived']-before['bytesReceived'])*8/(after['timestamp']-before['timestamp']),2))
    print('server RSS', next(x for x in pathlib.Path('/proc/%s/status'%server.pid).read_text().splitlines() if x.startswith('VmRSS')))
    for page in [a,b]:
        click(page);assert page.evaluate('!media&&!session&&!attempt&&audio.srcObject===null')
    print("PASS release")
    a.click('#ptt')
    a.reload()
    wait(a,"ready && ptt && binding.value==='Mouse4' && !held")
    print('PASS saved mode and binding')
    wait(a,'!!attempt?.live',timeout=10500)
    assert a.evaluate('ptt&&!held&&blocked()')
    click(a)
    print('PASS launch auto-join and retained PTT privacy')

    if os.environ.get('DUO_OLD_SERVER'):
        a.click('#squad');click(a)
        wait(a,"!session&&$('message').textContent.includes('1.1.0')")
        print('PASS older server refuses 4-seat offer with upgrade guidance')
