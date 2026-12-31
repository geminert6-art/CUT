from playwright.sync_api import sync_playwright,expect
import sys,pathlib,json,time,hashlib
root=pathlib.Path(sys.argv[1]);executable=sys.argv[2];video=sys.argv[3];audio=sys.argv[4]
url=json.loads((root/'ready').read_text())['url']
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=executable,args=['--no-sandbox'])
 page=b.new_page(viewport={'width':1366,'height':900},accept_downloads=True);errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
 page.goto(url);page.goto(url.split('/?')[0]+'/highprofile/editor.html')
 page.locator('#hp-new').click();page.locator('#hp-dialog-rate').select_option('240');page.locator('#hp-dialog-length').fill('1/20');page.get_by_role('button',name='Create',exact=True).click();expect(page.locator('#hp-frame')).to_have_attribute('max','11')
 for i,(kind,path) in enumerate([('video',video),('audio',audio)]):
  page.locator('#hp-import').click();page.locator('#hp-dialog-kind').select_option(kind);page.locator('#hp-dialog-file').set_input_files(path);page.get_by_role('button',name='Import',exact=True).last.click()
  expect(page.locator('#hp-sources .hp-source')).to_have_count(i+1,timeout=30000)
  expect(page.locator('#hp-track')).to_be_enabled(timeout=30000)
  page.locator('#hp-track').click();page.locator('#hp-dialog-kind').select_option(kind);page.locator('#hp-dialog-name').fill(kind.title());page.get_by_role('button',name='Add',exact=True).click();expect(page.locator('#hp-lanes .hp-row')).to_have_count(i+1)
  page.locator('#hp-sources .hp-source').nth(i).click()
  selector='#hp-video-preview' if kind=='video' else '#hp-audio-preview'
  el=page.locator(selector);expect(el).to_be_visible(timeout=15000)
  meta=el.evaluate('(v)=>({duration:v.duration,width:v.videoWidth||0,height:v.videoHeight||0,controls:v.controls,src:new URL(v.currentSrc).pathname})')
  assert meta['controls'] and meta['src'].startswith('/high/media/'),meta
  if kind=='video':assert (meta['width'],meta['height'])==(960,540) and abs(meta['duration']-2/30)<.004,meta
  else:assert abs(meta['duration']-.05)<.004,meta
  before=page.locator('#hp-ruler').get_attribute('aria-valuenow')
  el.evaluate('(v,t)=>new Promise((ok,no)=>{const timer=setTimeout(()=>no(Error("source seek timeout")),5000);v.addEventListener("seeked",()=>{clearTimeout(timer);ok(v.currentTime)},{once:true});v.currentTime=t})',1/30 if kind=='video' else .025)
  el.evaluate('async v=>{v.muted=true;await v.play();v.pause()}')
  assert page.locator('#hp-ruler').get_attribute('aria-valuenow')==before
  if kind=='video':page.screenshot(path=str(root/'source-preview.png'),full_page=True)
  page.get_by_role('button',name='Insert into timeline').click();page.get_by_role('button',name='Insert',exact=True).click();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(i+1)
 expect(page.locator('#hp-captions')).to_be_visible()
 if page.locator('#hp-captions').is_visible():
  page.locator('#hp-captions').click();dialog=page.locator('#hp-caption-dialog');expect(dialog).to_be_visible()
  dialog.get_by_role('button',name='Add cue',exact=True).click();dialog.get_by_label('Caption text').fill('Original test caption')
  dialog.get_by_label('Start (seconds)',exact=True).fill('1/120');dialog.get_by_label('End (seconds)',exact=True).fill('1/40')
  dialog.get_by_role('button',name='Apply caption',exact=True).click();expect(dialog.locator('.hp-caption-cue')).to_have_count(1,timeout=10000)
  dialog.get_by_role('button',name='Close',exact=True).click()
 expect(page.locator('#hp-export')).to_be_enabled();page.locator('#hp-export').click();expect(page.locator('#hp-download')).to_be_visible(timeout=60000)
 r=page.request.get(url.split('/?')[0]+'/api/high/jobs/current');assert r.ok
 receipt=r.json()['export'];assert receipt['styled']['activeFrames']==4 and receipt['styled']['visibleFrames']==4, receipt
 assert receipt['audio'] and receipt['presentedSamples']==2400 and receipt['frames']==12
 with page.expect_download(timeout=10000) as info:page.locator('#hp-download').click()
 download=info.value;download.save_as(str(root/'browser-verified.mp4'));assert (root/'browser-verified.mp4').stat().st_size>0
 page.screenshot(path=str(root/'desktop.png'),full_page=True);assert not errors,errors
 # The current job and verified download survive an ordinary reload.
 page.reload();expect(page.locator('#hp-download')).to_be_visible(timeout=10000);expect(page.locator('#hp-lanes .hp-clip')).to_have_count(2)
 page.set_viewport_size({'width':360,'height':800});page.screenshot(path=str(root/'mobile.png'),full_page=True);assert page.locator('html').evaluate('(e)=>e.scrollWidth <= window.innerWidth+1')
 print('PASS actual desktop/mobile restored editor: two real imports, source proxy play/seek, two tracks, styled captions and exact 240fps A/V export and download/reload; no page errors',hashlib.sha256((root/'browser-verified.mp4').read_bytes()).hexdigest())
 b.close()
