"""Linux integration: native Pion peers, Chromium UI and a real loopback server.
No microphone or public STUN is required for the text-only cases."""
from contextlib import ExitStack
from pathlib import Path
import hashlib, os, secrets, shutil, sqlite3, subprocess as sp, tempfile, time
from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parents[1]
errors = []
pages = []

def proc(name, **env):
    p=sp.Popen([tmp/name],env=dict(os.environ, **env),stdin=sp.PIPE,stdout=sp.PIPE,text=True)
    stack.callback(lambda: (p.kill(),p.wait()) if p.poll() is None else None)
    return p

def client(name,port,source,exe='client'):
    p=proc(exe,DUO_TEST_PORT=str(port),DUO_TEST_FILE=str(source),
           DUO_TEST_DOWNLOADS=str(tmp/name),DUO_TEST_CHAT_DIR=str(tmp/('history-'+name)),
           DUO_TEST_CHAT_KEY=secrets.token_hex(32))
    page=browser.new_page(viewport={'width':970,'height':746},locale='zh-CN')
    page.set_default_timeout(7500)
    page.on('pageerror',lambda err: errors.append(str(err)))
    page.goto(p.stdout.readline().strip())
    wait(page,'ready')
    page.fill('#name',name)
    page.fill('#invite',invite)
    page.click('#chatTab')
    page.wait_for_selector('#chatInfo.online')
    pages.append(page)
    return page

def wait(page,expr,timeout=8000):
    try:
        end=time.monotonic()+timeout/1000
        while time.monotonic()<end:
            if page.evaluate(expr):return
            if "队友已保存" in expr and page.inner_text("#fileTitle")=="传输未完成":break
            time.sleep(.03)
        raise AssertionError(expr)
    except Exception:
        for p in pages:
            print(p.locator('#sidePanel').inner_text(),flush=True)
        print(errors)
        raise

def status(p,expected,timeout=8000):
    wait(p,"$('fileTitle').textContent==="+repr(expected),timeout)

def send(a,b,target):
    if a.is_hidden('#filePanel'): a.click('#fileOpen')
    idx=a.evaluate("target=>Array.from($('fileTarget').options).findIndex(o=>o.text.startsWith(target+' · '))",target)
    assert idx>=0
    a.select_option('#fileTarget',index=idx)
    a.click('#fileMain')
    status(a,'确认发送')
    a.click('#fileMain')
    status(b,'收到文件邀请')

def sha(path):
    with path.open('rb') as f:return hashlib.file_digest(f,'sha256').digest()

def proof(p,name):
    if os.getenv('FILE_PREVIEW'): p.screenshot(path=os.environ['FILE_PREVIEW']+'-'+name+'.png')

with tempfile.TemporaryDirectory() as folder, ExitStack() as stack, sync_playwright() as pw:
    tmp=Path(folder)
    for name in ('server','client'):
        if os.getenv('TEST_'+name.upper()):
            shutil.copy(os.environ['TEST_'+name.upper()],tmp/name)
        else:
            sp.run(['go','build','-buildvcs=false','-trimpath','-o',tmp/name,'./cmd/'+name],cwd=root,check=True)
    browser=pw.chromium.launch(executable_path=os.getenv('CHROMIUM','/usr/bin/chromium'),
        args=['--allow-loopback-in-peer-connection','--force-webrtc-ip-handling-policy=default_public_interface_only',
              '--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream','--autoplay-policy=no-user-gesture-required'])
    server=proc('server')
    server.stdin.write('127.0.0.1\n')
    server.stdin.flush()
    for _ in range(150):
        if (tmp/'invite.txt').exists():break
        time.sleep(.03)
    invite=(tmp/'invite.txt').read_text().strip()
    big=tmp/'小队高光 - 决赛圈.mp4'
    big.write_bytes(os.urandom(12*1024*1024+71))
    empty=tmp/'空白文件.txt'
    empty.write_bytes(b'')
    a=client('阿橘',49501,big)
    b=client('小北',49502,empty)
    c=client('新月',49503,empty)
    wait(a,"$('fileTarget').length===2")
    send(a,b,'小北')
    assert not (tmp/'小北').exists()
    assert c.is_hidden('#fileSummary') and c.is_hidden('#filePanel')
    proof(b,'invite')
    b.click('#fileAlt')
    status(a,'传输未完成')
    assert '拒绝' in a.inner_text('#fileHint')
    assert not (tmp/'小北').exists()
    a.click('#fileMain')
    print('PASS explicit consent, decline and three-way routing')
    (tmp/'小北').mkdir()
    original=tmp/'小北'/big.name
    original.write_bytes(b'keep')
    send(a,b,'小北')
    b.click('#fileMain')
    wait(b,"!$('fileProgress').hidden || $('fileTitle').textContent==='传输未完成'",25000)
    proof(b,'transfer')
    status(a,'队友已保存',30000)
    status(b,'已保存到下载目录')
    proof(b,'saved')
    dest=tmp/'小北'/(big.stem+' (1)'+big.suffix)
    assert sha(dest)==sha(big) and original.read_bytes()==b'keep'
    assert not list((tmp/'小北').glob('*.part'))
    assert all(p.evaluate('!session') for p in pages)
    print('PASS binary, SHA-256, duplicate names, no voice session')
    a.click('#fileMain')
    b.click('#fileAlt')
    send(b,a,'阿橘')
    a.click('#fileMain')
    status(b,'队友已保存',25000)
    status(a,'已保存到下载目录')
    assert (tmp/'阿橘'/empty.name).read_bytes()==b''
    a.click('#fileAlt')
    b.click('#fileMain')
    print('PASS reverse direction and zero length')
    for p in [a,b]:
        p.click('#join')
        wait(p,'!!attempt?.live',16000)
    with big.open('r+b') as file:file.truncate(192*1024*1024)
    send(a,b,'小北')
    b.click('#fileMain')
    wait(b,"$('fileProgress').value>0",25000)
    wait(b,"$('fileProgress').value>=25")
    proof(b,'live')
    assert a.evaluate('updateBusy()')
    a.click('#fileAlt')
    status(b,'传输未完成')
    status(a,'传输未完成')
    assert not list((tmp/'小北').glob('*.part'))
    assert len(list((tmp/'小北').iterdir()))==2
    assert all(p.evaluate('!!attempt?.live') for p in (a,b))
    print('PASS cancel while in voice, partial cleanup and uninterrupted voice')
    with sqlite3.connect(tmp/'chat-data/chat.db') as db:
        assert db.execute("SELECT count(*) FROM messages").fetchone()[0]==0
    for p in (a,b): p.click('#fileBack')
    a.fill('#chatInput','文字正常')
    a.click('#chatSend')
    wait(b,"$('chatList').innerText.includes('文字正常')")
    assert not errors, errors
    print('PASS no transfers in chat history, text still available')
    if os.getenv('PRE_FILE_CLIENT') and os.getenv('PRE_FILE_SERVER'):
        shutil.copy(os.environ['PRE_FILE_CLIENT'],tmp/'legacy')
        d=client('老队友',49504,empty,'legacy')
        d.fill('#chatInput','来自旧版本')
        d.click('#chatSend')
        wait(a,"$('chatList').innerText.includes('来自旧版本')")
        assert a.evaluate("$('fileTarget').length===2")
        server.kill()
        server.wait()
        for page in pages:page.close()
        pages.clear()
        shutil.copy(os.environ['PRE_FILE_SERVER'],tmp/'previous')
        previous=proc('previous')
        e=client('兼容',49505,empty)
        e.click('#fileOpen')
        wait(e,"$('fileHint').innerText.includes('1.7.0')")
        assert e.is_disabled('#fileMain')
        e.click('#fileBack')
        e.fill('#chatInput','旧版服务端正常')
        e.click('#chatSend')
        wait(e,"$('chatList').innerText.includes('旧版服务端正常')")
        assert not errors,errors
        print('PASS previous client and server compatibility')
    browser.close()
