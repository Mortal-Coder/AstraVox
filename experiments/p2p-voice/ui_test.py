"""Two independent browser instances, fake microphones, actual WebRTC sockets.
Run with Python Playwright, Chromium and Go. No public STUN service required.
"""
from contextlib import ExitStack
import json
import os
from pathlib import Path
import socket
import struct
import subprocess
import tempfile
import threading

from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parent


def loopback_stun(sock):
    # Return each peer's own loopback endpoint as XOR-MAPPED-ADDRESS.
    while True:
        try:
            data, addr = sock.recvfrom(2048)
            if len(data) < 20 or data[:2] != b'\x00\x01' or data[4:8] != bytes.fromhex("2112a442"):
                continue
            value = struct.pack("!HHHHI", 32, 8, 1, addr[1] ^ 0x2112, 0x7f000001 ^ 0x2112a442)
            sock.sendto(struct.pack("!HH", 257, len(value)) + data[4:20] + value, addr)
        except OSError:
            return


def session(page, state):
    page.locator('#status[data-state="' + state + '"]').wait_for()


def sound(page, who="peerMeter"):
    page.wait_for_function("id => document.getElementById(id).value > 0.06", arg=who, polling=20)


def exchange(a, b, wrong_answer=None):
    a.click("#host")
    a.click("#action")
    a.wait_for_selector("#own")
    invite = a.input_value("#own")
    assert invite.startswith("AVV1-I.")
    b.click("#join")
    b.fill("#peer", invite)
    b.click("#action")
    b.wait_for_selector("#own")
    answer = b.input_value("#own")
    assert answer.startswith("AVV1-A.")
    if wrong_answer:
        a.fill("#peer", wrong_answer)
        a.click("#action")
        a.locator("#notice").filter(has_text="另一通").wait_for()
        assert a.input_value("#own") == invite
    a.fill("#peer", answer)
    a.click("#action")
    for page in [a, b]:
        session(page, "live")
        assert not page.input_value("#own") and not page.input_value("#peer")
    return invite, answer


def report(page):
    with page.expect_download() as download:
        page.click("#export")
    raw = Path(download.value.path()).read_text()
    assert not any(k in raw for k in ["127.0.0.1", "AVV1-", "a=candidate", "ice-pwd", "deviceId", "fingerprint"])
    data = json.loads(raw)
    last = data["samples"][-1]
    print(data["role"], data["state"], last, flush=True)
    assert last["sent"] > 30 and last["received"] > 30
    assert last["path"].startswith("UDP") and last["codec"] == "Opus"
    return data


with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw, ExitStack() as stack:
    sock = stack.enter_context(socket.socket(socket.AF_INET, socket.SOCK_DGRAM))
    sock.bind(("127.0.0.1", 0))
    threading.Thread(target=loopback_stun, args=(sock,), daemon=True).start()
    exe = Path(tmp) / ("voice.exe" if os.name == "nt" else "voice")
    subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-o", exe, "."], cwd=ROOT, check=True)
    processes, pages, errors = [], [], []
    for i in range(2):
        proc = subprocess.Popen([exe, "-no-browser", "-stun", "127.0.0.1:%d" % sock.getsockname()[1]],
                                stdout=subprocess.PIPE, text=True)
        stack.callback(lambda p=proc: (p.kill(), p.wait()) if p.poll() is None else None)
        processes.append(proc)
        browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM") or None,
                                     args=["--allow-loopback-in-peer-connection",
                                           "--disable-features=WebRtcHideLocalIpsWithMdns",
                                           "--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream"])
        stack.callback(browser.close)
        page = browser.new_page(viewport={"width": 1100 if i == 0 else 390, "height": 890})
        page.set_default_timeout(15000)
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.goto(proc.stdout.readline().strip().split()[-1])
        page.locator("#action:enabled").wait_for()
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        pages.append(page)
    a, b = pages
    a.click("#test")
    sound(a, "localMeter")
    a.click("#test")
    b.click("#join")
    b.fill("#peer", "AVV1-I.broken")
    b.click("#action")
    b.locator("#notice").filter(has_text="无效").wait_for()
    offer, answer = exchange(a, b)
    for page in pages:
        sound(page)
        assert page.evaluate("!document.querySelector('audio').paused")
    a.click("#mute")
    b.locator("#peerText").filter(has_text="已静音").wait_for()
    a.wait_for_timeout(600)
    assert a.locator("#localMeter").evaluate("el => el.value") < 0.01
    a.click("#mute")
    sound(b)
    b.click("#deaf")
    assert b.locator("audio").evaluate("el => el.muted")
    b.click("#deaf")
    print("PASS two-way audio, mute and output controls", flush=True)
    a.wait_for_timeout(int(os.getenv("VOICE_TEST_SECONDS", "3")) * 1000)
    a.click("#hang")
    for page in pages:
        session(page, "idle")
        assert page.locator("audio").evaluate("el => !el.srcObject")
    ra, rb = report(a), report(b)
    assert ra["session"] == rb["session"] and ra["session"]
    assert ra["state"] == "local-end" and rb["state"] in ("remote-end", "channel-closed")
    for page in pages:
        page.check("#listen")
    exchange(a, b, answer)
    for src, dst in [(a, b), (b, a)]:
        assert src.is_disabled("#mute")
        src.click("#tone")
        sound(dst)
        src.wait_for_timeout(1200)
    b.click("#hang")
    session(a, "idle")
    assert report(a)["listenOnly"] and report(b)["listenOnly"]
    for page, proc in zip(pages, processes):
        page.click("#exit")
        assert proc.wait(timeout=6) == 0
    assert not errors, errors
    print("PASS no-mic tones both ways, stale answer rejection, reports and hangup")
