from playwright.sync_api import sync_playwright,expect
import sys,pathlib,json,hashlib
root=pathlib.Path(sys.argv[1]);url=json.loads((root/'ready').read_text())['url'];original=pathlib.Path(sys.argv[3]);original_sha=hashlib.sha256(original.read_bytes()).hexdigest()
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=sys.argv[2],args=['--no-sandbox']);page=b.new_page(viewport={'width':1366,'height':900},accept_downloads=True);errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
 page.goto(url);page.goto(url.split('/?')[0]+'/highprofile/editor.html')
 page.locator('#hp-new').click();page.locator('#hp-dialog-length').fill('1/5');page.get_by_role('button',name='Create',exact=True).click();expect(page.locator('#hp-frame')).to_have_attribute('max','5')
 for mode in ['video-normalized','video-normalized-confirm']:
  page.locator('#hp-import').click();page.locator('#hp-dialog-kind').select_option(mode);page.locator('#hp-dialog-file').set_input_files(str(original));page.get_by_role('button',name='Import',exact=True).last.click()
  if mode=='video-normalized':
   expect(page.locator('#hp-job-title')).to_contain_text('failed',timeout=30000);expect(page.locator('#hp-source-note')).to_contain_text('Original');expect(page.locator('#hp-import')).to_be_enabled(timeout=30000)
  else:
   expect(page.locator('#hp-sources .hp-source')).to_have_count(1,timeout=60000);expect(page.locator('#hp-sources .hp-source')).to_contain_text('Verified normalized video');expect(page.locator('#hp-track')).to_be_enabled(timeout=30000)
 state=page.request.get(url.split('/?')[0]+'/api/high/state').json();src=state['sourceViews'][0];assert src['sha256']==original_sha and src['renderSha256']!=original_sha and src['normalized'] and src['proxy'],src
 page.locator('#hp-track').click();page.get_by_role('button',name='Add',exact=True).click();page.locator('#hp-sources .hp-source').click();expect(page.locator('#hp-video-preview')).to_be_visible(timeout=15000)
 page.get_by_role('button',name='Insert into timeline').click();page.get_by_role('button',name='Insert',exact=True).click();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(1)
 expect(page.locator('#hp-export')).to_be_enabled(timeout=12000);page.locator('#hp-export').click();expect(page.locator('#hp-download')).to_be_visible(timeout=90000)
 rec=page.request.get(url.split('/?')[0]+'/api/high/jobs/current').json()['export'];assert rec['frames']==6 and rec['stream']['ComparedFrames']==12,rec
 with page.expect_download() as dl:page.locator('#hp-download').click()
 dl.value.save_as(str(root/'normalized-edit.mp4'));assert hashlib.sha256((root/'normalized-edit.mp4').read_bytes()).hexdigest()==rec['sha256'];assert hashlib.sha256(original.read_bytes()).hexdigest()==original_sha
 page.reload();expect(page.locator('#hp-sources .hp-source')).to_contain_text('Verified normalized video');assert not errors,errors
 print('PASS actual WebM import strict refusal, explicit SDR confirmation, preserved original and canonical H264 proxy, verified editor export and reload',rec['sha256'])
 b.close()
