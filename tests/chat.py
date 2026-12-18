"""Run with Chromium, Python Playwright and Go. Optional v1.6.3 Linux binaries
DUO_OLD_CLIENT and DUO_OLD_SERVER enable real mixed-version checks."""
from contextlib import ExitStack
from pathlib import Path
import os, secrets, shutil, subprocess as sp, tempfile, time
from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parents[1]
errors = []
clients = {}
key = secrets.token_hex(32)


def wait(page, expression, timeout=8000):
    until = time.monotonic()+timeout/1000
    while time.monotonic() < until:
        if page.evaluate(expression):
            return
        time.sleep(.05)
    raise AssertionError((expression, page.inner_text('#message'), page.inner_text('#chatInfo'),errors))


def start(exe, port=0):
    proc = sp.Popen([tmp/exe], env=dict(os.environ, DUO_TEST_PORT=str(port),
                    DUO_TEST_CHAT_DIR=str(tmp/'chat'), DUO_TEST_CHAT_KEY=key),
                    stdin=sp.PIPE, stdout=sp.PIPE, text=True)
    stack.callback(lambda: (proc.kill(), proc.wait()) if proc.poll() is None else None)
    global current_server
    clients[port] = proc
    if not port:
        current_server = exe
        proc.stdin.write('127.0.0.1\n')
        proc.stdin.flush()
        for _ in range(150):
            if (tmp/'invite.txt').exists():
                break
            time.sleep(.02)
    return proc


def player(name, port, exe='client', mode='duo'):
    client = start(exe, port)
    page = browser.new_page(viewport={'width': 970, 'height': 746}, locale='zh-CN')
    page.context.grant_permissions(['clipboard-read', 'clipboard-write'])
    page.on('pageerror', lambda err: errors.append(str(err)))
    page.goto(client.stdout.readline().strip())
    wait(page, 'ready')
    page.fill('#name', name)
    page.fill('#invite', invite)
    if port == 49402:
        page.check('#remember')
    if exe=='client' and current_server=='server':
        wait(page,"$('chatInfo').classList.contains('online')")
    page.click('#'+mode)
    page.click('#join')
    wait(page, '!!attempt?.live', timeout=15000)
    return page


def leave(*pages):
    for p in pages:
        p.click('#join')
        wait(p, '!session')
    time.sleep(.3)


with tempfile.TemporaryDirectory() as folder, ExitStack() as stack, sync_playwright() as pw:
    tmp = Path(folder)
    for name in ('server', 'client'):
        sp.run(['go', 'build', '-buildvcs=false', '-trimpath', '-o', tmp/name, './cmd/'+name],
               cwd=root, check=True)
        old = os.getenv('DUO_OLD_'+name.upper())
        if old:
            shutil.copy(old, tmp/('old'+name))
    browser = pw.chromium.launch(executable_path=os.getenv('CHROMIUM', '/usr/bin/chromium'),
        args=['--allow-loopback-in-peer-connection', '--force-webrtc-ip-handling-policy=default_public_interface_only',
              '--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream',
              '--autoplay-policy=no-user-gesture-required'])
    server = start('server')
    invite = (tmp/'invite.txt').read_text().strip()
    a = player('阿橘', 49401)
    a.click('#chatTab')
    assert a.is_enabled('#chatInput')
    b = player('小北', 49402)
    wait(a, 'attempt?.chatPeers===1')
    a.bring_to_front()
    a.click('#copyRoom')
    assert a.evaluate('navigator.clipboard.readText()') == invite
    assert b.locator('.chatText').count() == 0
    a.click('#teamCode')
    a.fill('#chatInput', '0073-AB\n123')
    assert a.is_disabled('#chatSend')
    a.fill('#chatInput', '0073-AB')
    a.dispatch_event('#chatInput', 'keydown', {'key': 'Enter', 'isComposing': True})
    assert a.input_value('#chatInput') == '0073-AB'
    a.press('#chatInput', 'Enter')
    wait(a, "!$('chatInput').value")
    b.wait_for_selector('#chatBadge')
    b.bring_to_front()
    b.click('#chatTab')
    assert b.is_hidden('#chatBadge')
    b.click('.codeRow button')
    assert b.evaluate('navigator.clipboard.readText()') == '0073-AB'
    assert b.inner_text('.chatMeta strong') == '阿橘'
    b.click('#ptt')
    wait(b, "watch==='F8'")
    b.focus('#chatInput')
    wait(b, "watch==='' && blocked()")
    b.press('#chatInput', 'Escape')
    wait(b, "watch==='F8'")
    b.click('#free')
    if os.getenv('CHAT_PREVIEW'):
        b.fill('#chatInput', '收到，马上进队！')
        b.press('#chatInput', 'Enter')
        wait(b, "document.querySelectorAll('.chatText').length===2")
        b.wait_for_timeout(1600)
        b.screenshot(path=os.environ['CHAT_PREVIEW'])
    b.fill('#chatInput', '等我一下')
    b.press('#chatInput', 'Shift+Enter')
    b.keyboard.insert_text('<img src=x onerror=alert(1)>')
    b.click('#chatSend')
    wait(a, "document.querySelector('#chatList .chatRow:last-child .chatText')?.textContent.startsWith('等我')")
    assert a.locator('.chatText').last.text_content() == '等我一下\n<img src=x onerror=alert(1)>'
    assert a.locator('#chatList img').count() == 0
    b.fill('#chatInput', '🐱'*301)
    assert b.is_disabled('#chatSend')
    b.fill('#chatInput', '马上来')
    b.click('#mute')
    wait(a, 'peers[0]?.muted')
    leave(a, b)
    assert b.locator('.chatText').count() >= 2 and b.input_value('#chatInput')=='马上来'
    print('PASS duo chat, clipboard, IME, multiline, escaping, mute and leave')

    # With a remembered invite, opening the panel after a reload works offline.
    b.reload()
    wait(b, 'ready')
    b.click('#chatTab')
    wait(b, "document.querySelector('.codeRow .chatText')?.textContent==='0073-AB'")
    assert not b.evaluate('!!session') and b.is_hidden('#chatBadge')
    assert b.locator('.chatRow.mine').last.text_content().find('等我一下') >= 0
    assert b.locator('.chatText').count() == (3 if os.getenv('CHAT_PREVIEW') else 2)
    wait(b,"$('chatInfo').classList.contains('online')")
    assert b.is_checked('#saveChat') and b.is_enabled('#chatInput')
    assert b.locator('#chatList img').count() == 0
    if os.getenv('HISTORY_PREVIEW'):
        b.screenshot(path=os.environ['HISTORY_PREVIEW'])
    # A different valid invite must never display this room's history.
    other = invite.split('/')
    other[-1] = secrets.token_urlsafe(32)
    b.fill('#invite', '/'.join(other))
    wait(b, "!$('clearChat').disabled")
    assert not b.locator('.chatText').count()
    b.fill('#invite', invite)
    wait(b, "document.querySelector('.codeRow')")
    assert b.evaluate("!JSON.stringify(localStorage).includes('0073-AB')")
    b.uncheck('#saveChat')
    for page in [a,b]:
        page.click('#join')
        wait(page, '!!attempt?.live')
    wait(a, 'attempt.chatPeers===1')
    a.click('#chatTab')
    a.fill('#chatInput', '不应在乙端保存')
    a.press('#chatInput', 'Enter')
    wait(b, "$('chatList').lastChild?.querySelector('.chatText')?.textContent==='不应在乙端保存'")
    assert b.locator('.codeRow').count() == 1 and b.is_hidden('#chatBadge')
    leave(a,b)
    b.reload()
    wait(b, 'ready')
    b.click('#chatTab')
    wait(b, "document.querySelector('.codeRow')")
    assert not b.is_checked('#saveChat') and '不应在乙端保存' not in b.inner_text('#chatList')
    print('PASS offline history, room isolation, no duplicates/unread and save opt-out')

    # Restart the actual Go process, with neither browser storage nor a
    # remembered invitation. Restore only after the same invitation is entered.
    b.close()
    clients[49402].kill()
    clients[49402].wait()
    fresh = start('client', 49402)
    b = browser.new_page(viewport={'width':820,'height':640})
    b.goto(fresh.stdout.readline().strip())
    wait(b, 'ready')
    b.click('#chatTab')
    assert not b.locator('.chatText').count()
    b.fill('#invite', invite)
    wait(b, "document.querySelector('.codeRow')")
    assert b.locator('.codeRow .chatText').text_content() == '0073-AB'
    assert b.is_hidden('#chatBadge')
    b.click('#clearChat')
    assert b.locator('.codeRow').count()==1
    b.click('#clearChat')
    wait(b, "!$('chatList').childElementCount && !$('clearChat').disabled")
    b.reload()
    wait(b, 'ready')
    b.fill('#invite', invite)
    b.click('#chatTab')
    wait(b, "!$('clearChat').disabled")
    assert b.locator('.chatText').count()==0
    wait(b,"$('chatInfo').classList.contains('online')")
    assert b.locator('.chatText').count()==0
    assert len(list((tmp/'chat'/'49402').glob('*.bin')))==1
    print('PASS restart, manual invite restore and persistent clear')

    # B is offline, A has no microphone or WebRTC seat. Lose A and the server
    # before B signs in again. Only the new message may reappear after clear.
    b.close()
    a.click('#chatTab')
    a.evaluate("()=>{navigator.mediaDevices.getUserMedia=async()=>{throw Error('no device')}}")
    assert a.evaluate('!session&&!media')
    a.click('#teamCode')
    a.fill('#chatInput','0731-XYZ')
    a.press('#chatInput','Enter')
    wait(a,"!$('chatInput').value")
    a.close()
    server.kill()
    server.wait()
    server=start('server')
    time.sleep(.35)
    b=browser.new_page(viewport={'width':970,'height':746})
    b.add_init_script("navigator.mediaDevices.getUserMedia=async()=>{throw Error('no mic')}")
    # Use a new client process with the same encrypted history.
    fresh.kill()
    fresh.wait()
    fresh=start('client',49402)
    b.goto(fresh.stdout.readline().strip())
    wait(b,'ready')
    b.fill('#name','小北')
    b.fill('#invite',invite)
    wait(b,"$('chatInfo').classList.contains('online') && !$('chatBadge').hidden")
    assert b.inner_text('#chatBadge')=='1' and b.evaluate('!session&&!media')
    b.click('#chatTab')
    assert b.locator('.chatText').all_text_contents()==['0731-XYZ']
    assert b.locator('.chatRow.mine').count()==0
    b.fill('#chatInput','收到，晚上八点见')
    b.press('#chatInput','Enter')
    wait(b,"!$('chatInput').value && document.querySelectorAll('.chatText').length===2")
    if os.getenv('OFFLINE_PREVIEW'):
        b.screenshot(path=os.environ['OFFLINE_PREVIEW'])
    print('PASS offline catch-up after sender exit and server restart without audio')
    # Simulate a dropped first send. The same nonce must survive reconnect.
    b.evaluate("""()=>{
      const original=WebSocket.prototype.send;
      window.attempted=[];
      WebSocket.prototype.send=function(raw){
        const m=JSON.parse(raw);
        if(m.type==='post'){
          attempted.push(m.nonce);
          if(attempted.length===1){this.close();return}
        }
        return original.call(this,raw);
      }
    }""")
    b.fill('#chatInput','retry-once')
    b.click('#chatSend')
    wait(b,"!$('chatInput').value && attempted.length===2")
    assert b.evaluate('attempted[0]===attempted[1]')
    wait(b,"$('chatList').lastChild?.innerText.includes('retry-once')")
    assert b.locator('.chatText').all_text_contents().count('retry-once')==1
    print('PASS interrupted send retries with the same token')
    b.close()
    if os.getenv('DUO_CHAT_CLIENT'):
        shutil.copy(os.environ['DUO_CHAT_CLIENT'],tmp/'chatclient')
        legacy=player('旧版',49409,'chatclient')
        new=player('新版',49410)
        legacy.click('#chatTab')
        legacy.fill('#chatInput','旧版发给新版')
        legacy.click('#chatSend')
        wait(new,"$('chatList').lastChild?.innerText.includes('旧版发给新版')")
        new.click('#chatTab')
        new.fill('#chatInput','新版发给旧版')
        new.click('#chatSend')
        wait(legacy,"$('chatList').lastChild?.innerText.includes('新版发给旧版')")
        assert legacy.locator('.chatText').count()==2
        leave(legacy,new)
        new.close()
        legacy.close()
        print('PASS v1.7 live chat bridge both directions')
    if (tmp/'oldclient').exists():
        a = player('新甲', 49403, mode='squad')
        old = player('原版', 49404, 'oldclient', 'squad')
        a.click('#chatTab')
        wait(a, "peers.filter(Boolean).length===1")
        assert a.is_enabled('#chatInput') and '文字在线' in a.inner_text('#chatInfo')
        b = player('新乙', 49405, mode='squad')
        c = player('新丙', 49406, mode='squad')
        wait(a, "attempt.chatPeers===2 && peers.filter(Boolean).length===3")
        a.fill('#chatInput', '四排组队')
        a.click('#chatSend')
        for p in (b, c):
            p.wait_for_selector('#chatBadge')
        old.click('#mute')
        wait(a, "peers.some(p=>p?.name==='原版'&&p.muted)")
        leave(a, b, c, old)
        print('PASS mixed four-seat chat and legacy mute')

    if os.getenv('DUO_CHAT_SERVER'):
        server.kill()
        server.wait()
        shutil.copy(os.environ['DUO_CHAT_SERVER'],tmp/'chatserver')
        server=start('chatserver')
        time.sleep(.35)
        a=player('甲',49411)
        b=player('乙',49412)
        a.click('#chatTab')
        wait(a,"!$('chatInput').disabled")
        a.fill('#chatInput','旧服实时')
        a.click('#chatSend')
        wait(b,"$('chatList').lastChild?.innerText.includes('旧服实时')")
        leave(a,b)
        print('PASS v1.5 server live fallback')
    if (tmp/'oldserver').exists():
        server.kill()
        server.wait()
        server = start('oldserver')
        time.sleep(.3)
        a = player('新版', 49407)
        b = player('队友', 49408)
        a.click('#chatTab')
        wait(a, "peers.filter(Boolean).length===1")
        assert a.is_disabled('#chatInput') and '1.5.0' in a.inner_text('#chatInfo')
        a.evaluate("send(attempt.ws,{type:'chat',text:'blocked'})")
        a.click('#mute')
        wait(b, 'peers[0]?.muted', timeout=3000)
        leave(a, b)
        print('PASS legacy server stays connected and chat is blocked')
    assert not errors, errors
