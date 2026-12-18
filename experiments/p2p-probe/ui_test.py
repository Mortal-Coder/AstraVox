"""Smoke test two real local processes. Requires playwright and Chromium."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
from contextlib import ExitStack
from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parent
with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw, ExitStack() as stack:
    exe = Path(tmp) / ('probe.exe' if os.name == 'nt' else 'probe')
    subprocess.run(['go', 'build', '-trimpath', '-o', exe, '.'], cwd=root, check=True)
    browser = pw.chromium.launch(executable_path=os.getenv('CHROMIUM') or None)
    clients, pages, codes, reports, errors = [], [], [], [], []
    def capture(page, name):
        if os.getenv('PREVIEW'):
            page.screenshot(path=str(Path(os.environ['PREVIEW']) / (name + '.png')), full_page=True)
    def wait(page, stage, timeout=15000):
        page.wait_for_selector(f'#stage[data-stage="{stage}"]', timeout=timeout)
    for i in range(2):
        p = subprocess.Popen([exe, '-no-browser', '-stun', '127.0.0.1:54321'], stdout=subprocess.PIPE, text=True)
        clients.append(p)
        stack.callback(lambda p=p: (p.kill(), p.wait()) if p.poll() is None else None)
        page = browser.new_page(viewport={'width': 1200 if i == 0 else 390,'height': 820})
        page.on('pageerror', lambda error: errors.append(str(error)))
        page.goto(p.stdout.readline().strip().split()[-1])
        wait(page,'idle')
        assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
        capture(page, 'probe-idle-'+str(i))
        if i == 0:
            page.select_option('#mode','diagnose')
            page.click('#action')
            wait(page,'done')
            capture(page,'probe-single')
            assert not page.is_visible('#exchange') and page.is_visible('#detail')
            with page.expect_download() as dl:
                page.click('#export')
            raw=Path(dl.value.path()).read_text()
            assert '127.0.0.1' not in raw and '54321' not in raw
            assert len(json.loads(raw)['Network']['Checks'])==2
            page.click('#reset')
            wait(page,'idle')
        page.select_option('#mode','loop')
        page.click('#action')
        wait(page,'waiting')
        codes.append(page.input_value('#own'))
        pages.append(page)
    pages[0].fill('#peer',codes[0])
    pages[0].click('#action')
    pages[0].locator("#error").filter(has_text="本机").wait_for()
    for i,page in enumerate(pages):
        page.fill('#peer', codes[1-i])
        page.click('#action')
    for page in pages:
        wait(page,'testing')
    print('PASS independent processes, exchanged codes, started UDP')
    for i,page in enumerate(pages):
        wait(page,'done',48000)
        capture(page,'probe-result-'+str(i))
        with page.expect_download() as info:
            page.click('#export')
        data = Path(info.value.path()).read_text()
        r = json.loads(data)
        assert all(c not in data for c in codes)
        assert r['ICE']['Answers'] and r['ICE']['Inbound']
        assert r['FinishConfirmed'] and r['PeerFinished'] and r['IncomingLossPct'] is not None
        assert '127.0.0.1' not in data and not r['Network']['Checks']
        assert r['Sent'] == 1500 and r['Replies'] > 0 and r['Received'] > 0
        assert r['LossPct'] == (1500-r['Replies'])*100/1500
        assert len(r['SeriesMS']) == 30 and 'host' in r['Path']
        reports.append(r)
        print(i, {k:r[k] for k in ('Path','ConnectMS','Replies','Received','P95MS','JitterMS','LossPct')})
        page.click('#reset')
        wait(page,'idle')
        assert not page.input_value('#own') and not page.input_value('#peer')
        page.click('#exit')
        assert clients[i].wait(timeout=6) == 0
    assert reports[0]['Session']==reports[1]['Session'] and reports[0]['Session']
    assert not errors, errors
    print('PASS full 30s test, matching session, sanitized JSON, reset and exit')
    browser.close()
