"""Focused actual browser review of one newly encoded synthetic paired edit.
Test-only protected-contract adapter; no native Windows or installed UI claim.
Never print opaque tokens, browser origins, or local fixture paths.
"""
import hashlib
import json
import sys
from pathlib import Path

from playwright.sync_api import expect, sync_playwright


def run(c):
    origin = c['origin']
    errors, blocked, downloads = [], [], []
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=c['chrome'], headless=True,
                                     args=['--disable-background-networking', '--disable-dev-shm-usage'])
        context = browser.new_context(viewport={'width': 1280, 'height': 900}, accept_downloads=True,
                                      reduced_motion='reduce')
        # Existing production CSP permits media-src blob: but intentionally
        # not connect-src blob:. Observe exact Blob bytes/lifetime through
        # test instrumentation before URL creation; never fetch the Blob or
        # weaken CSP. Store only its digest promise/length and revocation.
        context.add_init_script("""(()=>{const create=URL.createObjectURL.bind(URL),revoke=URL.revokeObjectURL.bind(URL),records=new Map();Object.defineProperty(window,'__reviewProbe',{value:records});URL.createObjectURL=b=>{const u=create(b);if(b instanceof Blob){const promise=b.arrayBuffer().then(x=>crypto.subtle.digest('SHA-256',x)).then(x=>Array.from(new Uint8Array(x),v=>v.toString(16).padStart(2,'0')).join(''));records.set(u,{size:b.size,hash:promise,revoked:false})}return u};URL.revokeObjectURL=u=>{const entry=records.get(u);if(entry)entry.revoked=true;return revoke(u)}})()""")
        page = context.new_page()
        page.on('pageerror', lambda _: errors.append('unexpected JS error'))
        page.on('download', lambda x: downloads.append(x.suggested_filename))
        context.route('**/*', lambda r: r.continue_() if any(r.request.url.startswith(x)
                      for x in (origin+'/', 'blob:'+origin+'/', 'data:')) else (blocked.append('unexpected request'), r.abort())[-1])
        page.goto(c['url'], wait_until='domcontentloaded')
        expect(page.locator('#status')).to_contain_text('Create or open')
        expect(page.locator('#review-original')).to_be_disabled()
        expect(page.locator('#review-output')).to_be_disabled()
        player = page.locator('#review-video')
        expect(player).to_be_hidden()
        assert page.url == origin+'/' and not context.cookies()

        def no_player():
            expect(player).to_be_hidden()
            assert player.evaluate("v=>!v.hasAttribute('src') && v.paused")

        def revoked(url):
            assert page.evaluate('url=>window.__reviewProbe.get(url)?.revoked===true', url)

        def open_and_play(button, kind, digest, duration):
            page.locator(button).click()
            expect(player).to_be_visible(timeout=20000)
            page.wait_for_function('''()=>{const v=document.getElementById('review-video');return v.readyState>=2&&v.videoWidth===1280&&v.videoHeight===720&&Number.isFinite(v.duration)}''', timeout=12000)
            url = player.evaluate('v=>v.currentSrc')
            assert url.startswith('blob:'+origin+'/') and '/high/exports/' not in url
            assert player.evaluate('v=>v.paused&&!v.autoplay&&!v.controls&&!v.muted')
            expect(page.locator('#status')).to_contain_text('opened for local review')
            mute = page.locator('#review-mute'); expect(mute).to_be_enabled()
            mute.click(); expect(mute).to_have_text('Unmute review'); assert player.evaluate('v=>v.muted')
            mute.click(); expect(mute).to_have_text('Mute review'); assert not player.evaluate('v=>v.muted')
            assert abs(player.evaluate('v=>v.duration')-duration) <= .055
            got_hash = page.evaluate('url=>window.__reviewProbe.get(url)?.hash', url)
            assert page.evaluate('url=>window.__reviewProbe.get(url)?.revoked===false', url)
            assert got_hash == digest
            expect(page.locator('#review-label')).to_contain_text(kind)
            seek = page.locator('#review-seek')
            expect(seek).to_be_enabled()
            # Use the visible seek slider, then the explicit accessible Play
            # control. Metadata alone does not count as decoded playback.
            box = seek.bounding_box()
            seek.click(position={'x': round(box['width']*.25), 'y': round(box['height']*.5)})
            page.wait_for_function('''d=>{const v=document.getElementById('review-video');return !v.seeking&&v.currentTime>d*.1&&v.currentTime<d*.5}''', arg=duration, timeout=10000)
            start = player.evaluate('v=>v.currentTime')
            page.locator('#review-play').click()
            page.wait_for_function('''start=>{const v=document.getElementById('review-video');return v.currentTime>start+.06&&v.getVideoPlaybackQuality().totalVideoFrames>0&&typeof v.webkitAudioDecodedByteCount==='number'&&v.webkitAudioDecodedByteCount>0}''', arg=start, timeout=10000)
            if not player.evaluate('v=>v.paused'):
                page.locator('#review-play').click()
            page.wait_for_function("()=>document.getElementById('review-video').paused")
            return url

        page.locator('#name').fill('One coherent review fixture')
        page.locator('#create').click()
        expect(page.locator('#current')).to_contain_text('One coherent review fixture')
        source = Path(c['source']).read_bytes()
        page.locator('#file').set_input_files(c['source'])
        expect(page.locator('#source')).to_contain_text('48 frames', timeout=30000)
        expect(page.locator('#review-original')).to_be_enabled()
        original_url = open_and_play('#review-original', 'ORIGINAL', hashlib.sha256(source).hexdigest(), 1.6)
        page.locator('#lut').set_input_files(c['cube'])
        expect(page.locator('#lut-state')).to_contain_text('Verified immutable .cube')
        no_player(); revoked(original_url)
        expect(page.locator('#review-original')).to_be_enabled()
        page.locator('#first').fill('5'); page.locator('#last').fill('17')
        page.locator('#save').click(); expect(page.locator('#saved-state')).to_have_text('Saved range + grade')
        page.locator('#cue-text').fill('Linked color and sound')
        page.locator('#cue-first').fill('2'); page.locator('#cue-end').fill('10')
        page.locator('#save-caption').click(); expect(page.locator('#caption-state')).to_have_text('Saved caption')
        expect(page.locator('#review-output')).to_be_disabled()
        page.locator('#render').click()
        expect(page.locator('#review-output')).to_be_enabled(timeout=100000)
        proof = page.evaluate("api('/pilot/jobs').then(j=>j.export)")
        assert proof['audio'] and proof['frames'] == 12 and proof['presentedSamples'] == 19200 and proof['styled']['visibleFrames'] == 8
        target = origin+proof['downloadUrl']

        def wrong_header(route):
            response = route.fetch()
            headers = response.headers.copy(); headers['x-cut-lut-intensity'] = '1'
            route.fulfill(response=response, headers=headers)

        def wrong_bytes(route):
            response = route.fetch()
            body = bytearray(response.body()); assert len(body) == proof['bytes']; body[0] ^= 1
            route.fulfill(response=response, body=bytes(body))

        for handler, text in ((wrong_header, 'count changed'), (wrong_bytes, 'integrity check failed')):
            page.route(target, handler)
            try:
                page.locator('#review-output').click()
                expect(page.locator('#status')).to_contain_text(text, timeout=12000)
                no_player(); assert not downloads
            finally:
                page.unroute(target, handler)
            expect(page.locator('#review-output')).to_be_enabled()

        output_url = open_and_play('#review-output', 'VERIFIED OUTPUT', proof['sha256'], .4)
        if c.get('screen'):
            # Seek to an authored cue frame and inspect actual decoded output.
            seek = page.locator('#review-seek'); box = seek.bounding_box()
            seek.click(position={'x': round(box['width']*.52), 'y': round(box['height']*.5)})
            page.wait_for_function('''()=>{const v=document.getElementById('review-video');return !v.seeking&&v.currentTime>.12&&v.currentTime<.28}''')
            page.screenshot(path=c['screen'], full_page=True, animations='disabled')
        # Download still independently verifies the current winning receipt,
        # never sends a stale or cached review Blob.
        with page.expect_download(timeout=30000) as event:
            page.locator('#download').click()
        event.value.save_as(c['output'])
        data = Path(c['output']).read_bytes()
        assert len(data) == proof['bytes'] and hashlib.sha256(data).hexdigest() == proof['sha256']
        page.locator('#last').fill('16'); no_player(); revoked(output_url)
        expect(page.locator('#review-output')).to_be_disabled()
        page.locator('#reset').click(); expect(page.locator('#review-output')).to_be_enabled()
        output_url = open_and_play('#review-output', 'VERIFIED OUTPUT', proof['sha256'], .4)
        saved = page.evaluate("api('/pilot/state')")
        page.locator('#projects').select_option(saved['workspaceId']); page.locator('#open').click()
        expect(page.locator('#status')).to_contain_text('Reopened saved linked project')
        no_player(); revoked(output_url)
        expect(page.locator('#review-original')).to_be_disabled()
        expect(page.locator('#review-output')).to_be_disabled()
        assert page.evaluate("url=>localRequest(url).then(r=>r.status)", proof['downloadUrl']) == 404
        page.set_viewport_size({'width':390, 'height':844})
        assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
        page.locator('#name').fill('Separate empty project'); page.locator('#create').click()
        expect(page.locator('#current')).to_contain_text('Separate empty project')
        no_player(); expect(page.locator('#review-original')).to_be_disabled()
        page.locator('#quit').click(); expect(page.locator('#status')).to_contain_text('closed')
        assert page.evaluate("sessionStorage.getItem('cut.styledlinked.session.v1')===null")
        assert len(downloads) == 1 and not errors and not blocked and not context.cookies()
        browser.close()
    print('Actual Chromium original and verified export playback/seek with decoded picture and audio bytes, explicit review, no autoplay, exact local Blob hashes, forged header/body refusal, fresh download, dirty/reopen/switch/quit revocation and phone-width layout. Portable fixture only.')


if __name__ == '__main__':
    run(json.load(sys.stdin))
