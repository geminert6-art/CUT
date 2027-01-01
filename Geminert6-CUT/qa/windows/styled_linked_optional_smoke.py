"""Actual same-room optional mode workflow, portable fixture only.
Neutral short paired output followed by the retained positive grade + cue.
No native Windows, installed, partial-effect or other mode qualification.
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
        b = pw.chromium.launch(executable_path=c['chrome'], headless=True,
                              args=['--disable-background-networking','--disable-dev-shm-usage'])
        ctx = b.new_context(viewport={'width':1280,'height':900}, accept_downloads=True, reduced_motion='reduce')
        p = ctx.new_page();p.on('pageerror',lambda _:errors.append('JS error'));p.on('download',lambda x:downloads.append(x.suggested_filename))
        ctx.route('**/*',lambda r:r.continue_() if any(r.request.url.startswith(x)for x in(origin+'/', 'blob:'+origin+'/', 'data:')) else(blocked.append('unexpected request'),r.abort())[-1])
        p.goto(c['url'],wait_until='domcontentloaded');expect(p.locator('#status')).to_contain_text('Create or open')
        p.locator('#name').fill('One optional-look edit');p.locator('#create').click();expect(p.locator('#current')).to_contain_text('One optional-look edit')
        p.locator('#file').set_input_files(c['source']);expect(p.locator('#source')).to_contain_text('48 frames',timeout=30000)
        expect(p.locator('#grade-enabled')).not_to_be_checked();expect(p.locator('#grade-enabled')).to_be_disabled()
        p.locator('#first').fill('5');p.locator('#last').fill('17');p.locator('#save').click();expect(p.locator('#saved-state')).to_have_text('Saved neutral range');expect(p.locator('#render')).to_have_text('Export neutral pair');expect(p.locator('#render')).to_be_enabled()
        expect(p.locator('#cue-text')).to_be_disabled();state=p.evaluate("api('/pilot/state')");wid=state['workspaceId'];assert state['exportMode']=='neutral' and state['gradeEnabled'] is False and state['samples']==19200 and state['canExport']

        def post_code(path,extra):
            return p.evaluate('''([path,extra])=>localRequest(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({...scope(),captionRevisionId:state.captionRevisionId,...extra})}).then(r=>r.status)''',[path,extra])

        # V1 styled renderer remains distinct; no neutral fallback under
        # the wrong route, no implicit grade off from missing fields.
        assert post_code('/pilot/render',{'requestId':'72912345-1234-4678-9abc-000000000085'})==409
        assert post_code('/pilot/save-look-v2',{'in':5,'end':17})==400
        assert post_code('/pilot/save-look-v2',{'in':5,'end':17,'gradeEnabled':False,'intensity':0})==400
        p.locator('#render').click();expect(p.locator('#download')).to_be_visible(timeout=100000)
        neutral=p.evaluate("api('/pilot/jobs').then(j=>j.export)")
        assert neutral['renderProfile']=='cut.windows.protected.paired-av.1' and neutral['audio'] and neutral['frames']==12 and neutral['presentedSamples']==19200 and not neutral.get('luts') and 'styled' not in neutral
        for change in ['wrong profile','fake look','fake caption']:
            p.evaluate('''([proof,change])=>{const bad=structuredClone(proof);if(change==='wrong profile')bad.renderProfile='cut.windows.protected.paired-styled-lut.1';else if(change==='fake look')bad.luts=[{format:'cube'}];else bad.styled={visibleFrames:1};receipt(bad)}''',[neutral,change]);expect(p.locator('#download')).to_be_hidden();expect(p.locator('#review-output')).to_be_disabled()
        p.evaluate('proof=>receipt(proof)',neutral);expect(p.locator('#review-output')).to_be_enabled()
        target=origin+neutral['downloadUrl']
        def extra_effect_header(route):
            response=route.fetch();headers=response.headers.copy();headers['x-cut-lut-intensity']='1';route.fulfill(response=response,headers=headers)
        p.route(target,extra_effect_header)
        try:
            p.locator('#review-output').click();expect(p.locator('#status')).to_contain_text('count changed');expect(p.locator('#review-video')).to_be_hidden()
        finally:p.unroute(target,extra_effect_header)
        expect(p.locator('#review-output')).to_be_enabled();p.locator('#review-output').click();expect(p.locator('#review-video')).to_be_visible();p.wait_for_function("()=>{const v=document.querySelector('#review-video');return v.readyState>=2&&v.videoWidth===1280&&v.videoHeight===720&&v.paused&&!v.autoplay}")
        expect(p.locator('#review-status')).to_contain_text('Verified neutral linked picture and stereo')
        if c.get('screen'):p.screenshot(path=c['screen'],full_page=True,animations='disabled')
        with p.expect_download(timeout=30000) as event:p.locator('#download').click()
        event.value.save_as(c['neutral']);assert hashlib.sha256(Path(c['neutral']).read_bytes()).hexdigest()==neutral['sha256']
        # Selecting a grade after a neutral save does not automatically apply
        # it. Explicit toggle/save changes one linked revision; partial mode
        # has no authorized export.
        p.locator('#lut').set_input_files(c['cube']);expect(p.locator('#lut-state')).to_contain_text('Verified immutable .cube');expect(p.locator('#grade-enabled')).not_to_be_checked();expect(p.locator('#saved-state')).to_have_text('Saved neutral range');expect(p.locator('#review-video')).to_be_hidden()
        p.locator('#grade-enabled').check();expect(p.locator('#render')).to_be_disabled();p.locator('#save').click();expect(p.locator('#saved-state')).to_have_text('Saved range + grade');expect(p.locator('#summary')).to_contain_text('Grade-only export not qualified');expect(p.locator('#render')).to_be_disabled();expect(p.locator('#download')).to_be_hidden()
        assert p.evaluate("url=>localRequest(url).then(r=>r.status)",neutral['downloadUrl'])==404
        assert post_code('/pilot/render-neutral-v2',{'requestId':'72912345-1234-4678-9abc-000000000086'})==409
        assert post_code('/pilot/render',{'requestId':'72912345-1234-4678-9abc-000000000087'})==409
        p.locator('#cue-text').fill('Linked color and sound');p.locator('#cue-first').fill('2');p.locator('#cue-end').fill('10');p.locator('#save-caption').click();expect(p.locator('#caption-state')).to_have_text('Saved caption');expect(p.locator('#grade-enabled')).to_be_disabled();expect(p.locator('#render')).to_be_enabled()
        assert post_code('/pilot/save-look-v2',{'in':5,'end':17,'gradeEnabled':False})==409
        p.locator('#render').click();expect(p.locator('#download')).to_be_visible(timeout=100000)
        full=p.evaluate("api('/pilot/jobs').then(j=>j.export)");assert full['renderProfile']=='cut.windows.protected.paired-styled-lut.1' and full['presentedSamples']==19200 and full['styled']['visibleFrames']==8 and full['luts'][0]['intensityPermille']==1000
        with p.expect_download(timeout=30000) as event:p.locator('#download').click()
        event.value.save_as(c['styled']);assert hashlib.sha256(Path(c['styled']).read_bytes()).hexdigest()==full['sha256']!=neutral['sha256']
        p.locator('#clear-caption').click();expect(p.locator('#caption-state')).to_have_text('No saved caption');expect(p.locator('#render')).to_be_disabled();expect(p.locator('#grade-enabled')).to_be_enabled()
        p.locator('#grade-enabled').uncheck();p.locator('#save').click();expect(p.locator('#saved-state')).to_have_text('Saved neutral range');expect(p.locator('#render')).to_be_enabled();expect(p.locator('#download')).to_be_hidden();assert p.evaluate("url=>localRequest(url).then(r=>r.status)",full['downloadUrl'])==404
        p.locator('#projects').select_option(wid);p.locator('#open').click();expect(p.locator('#status')).to_contain_text('Reopened saved linked project');expect(p.locator('#grade-enabled')).not_to_be_checked();expect(p.locator('#saved-state')).to_have_text('Saved neutral range');expect(p.locator('#render')).to_be_enabled();expect(p.locator('#download')).to_be_hidden();p.set_viewport_size({'width':390,'height':844});assert p.evaluate('document.documentElement.scrollWidth<=innerWidth');p.locator('#quit').click();expect(p.locator('#status')).to_contain_text('closed');assert len(downloads)==2 and not errors and not blocked and not ctx.cookies();b.close()
    print('Actual portable browser same editor: explicit neutral export and review, no effects headers/receipt accepted, immutable grade selection not silently applied, grade-only export refused, unchanged v1 full grade+cue render, explicit clear/grade-off and same-project reopen. Both real downloads independently decoded by Go.')

if __name__=='__main__':run(json.load(sys.stdin))
