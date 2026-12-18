"""Run with Chromium, Python Playwright and Go. Optional v1.6.3 Linux binaries
DUO_OLD_CLIENT and DUO_OLD_SERVER enable real mixed-version checks."""
from contextlib import ExitStack
from pathlib import Path
import os, shutil, subprocess as sp, tempfile, time
from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parents[1]
errors = []


def wait(page, expression, timeout=8000):
    until = time.monotonic()+timeout/1000
    while time.monotonic() < until:
        if page.evaluate(expression):
            return
        time.sleep(.05)
    raise AssertionError((expression, page.inner_text('#message'), errors))


def start(exe, port=0):
    proc = sp.Popen([tmp/exe], env=dict(os.environ, DUO_TEST_PORT=str(port)),
                    stdin=sp.PIPE, stdout=sp.PIPE, text=True)
    stack.callback(lambda: (proc.kill(), proc.wait()) if proc.poll() is None else None)
    if not port:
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
    assert a.is_disabled('#chatInput')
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
    assert b.locator('.chatText').count() == 0 and not b.input_value('#chatInput')
    print('PASS duo chat, clipboard, IME, multiline, escaping, mute and leave')

    if (tmp/'oldclient').exists():
        a = player('新甲', 49403, mode='squad')
        old = player('原版', 49404, 'oldclient', 'squad')
        a.click('#chatTab')
        wait(a, "peers.filter(Boolean).length===1")
        assert a.is_disabled('#chatInput') and '1.7.0' in a.inner_text('#chatInfo')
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
