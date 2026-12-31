from playwright.sync_api import sync_playwright,expect
import sys,pathlib,json,hashlib
enhanced='--motion-spatial' in sys.argv;preview='--preview' in sys.argv;lutpath=sys.argv[sys.argv.index('--lut')+1] if '--lut' in sys.argv else None;root=pathlib.Path(sys.argv[1]);url=json.loads((root/'ready').read_text())['url'];video,mp3,wav=sys.argv[3:6]
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=sys.argv[2],args=['--no-sandbox'])
 page=b.new_page(viewport={'width':1366,'height':900},accept_downloads=True);errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
 page.goto(url);page.goto(url.split('/?')[0]+'/highprofile/editor.html')
 page.locator('#hp-new').click();page.locator('#hp-dialog-rate').select_option('30');page.locator('#hp-dialog-length').fill('1/5');page.get_by_role('button',name='Create',exact=True).click();expect(page.locator('#hp-frame')).to_have_attribute('max','5')
 for i,(kind,path) in enumerate([('video',video),('audio-normalized',mp3),('audio',wav)]):
  page.locator('#hp-import').click();page.locator('#hp-dialog-kind').select_option(kind);page.locator('#hp-dialog-file').set_input_files(path);page.get_by_role('button',name='Import',exact=True).last.click();expect(page.locator('#hp-sources .hp-source')).to_have_count(i+1,timeout=30000);expect(page.locator('#hp-track')).to_be_enabled(timeout=30000)
  page.locator('#hp-track').click();page.locator('#hp-dialog-kind').select_option('video' if i==0 else 'audio');page.locator('#hp-dialog-name').fill(['Video','Normalized music fixture','Tone layer'][i]);page.get_by_role('button',name='Add',exact=True).click();expect(page.locator('#hp-lanes .hp-row')).to_have_count(i+1)
  page.locator('#hp-sources .hp-source').nth(i).click()
  if i==1:
   expect(page.locator('#hp-sources .hp-source').nth(i)).to_contain_text('Verified normalized audio')
   expect(page.locator('#hp-audio-preview')).to_be_visible(timeout=20000)
  page.get_by_role('button',name='Insert into timeline').click();page.locator('#hp-dialog-track').select_option(label=['Video','Normalized music fixture','Tone layer'][i]);page.get_by_role('button',name='Insert',exact=True).click();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(i+1)
  page.locator('#hp-lanes .hp-clip').nth(i).click()
  if not i:
   page.get_by_role('button',name='Speed',exact=True).click();page.locator('#hp-dialog-speed').fill('1/4');page.get_by_role('button',name='Apply',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
   page.get_by_role('button',name='Video effects',exact=True).click();page.locator('#hp-dialog-scale').fill('80');page.locator('#hp-dialog-saturation').fill('85');page.get_by_role('button',name='Apply effects',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
   if enhanced:
    page.get_by_role('button',name='Motion presets',exact=True).click();page.locator('#hp-dialog-preset').select_option('zoom');page.get_by_role('button',name='Apply motion',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
   if preview:
    page.get_by_role('button',name='Speed ramp',exact=True).click();page.locator('#hp-dialog-preset').select_option('accelerate');page.get_by_role('button',name='Apply speed ramp',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
   if lutpath:
    page.get_by_role('button',name='Import color LUT',exact=True).click();page.locator('#hp-dialog-file').set_input_files(lutpath);page.locator('#hp-dialog-intensity').fill('75');page.get_by_role('button',name='Import and apply LUT',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
    page.get_by_role('button',name='LUT intensity',exact=True).click();page.locator('#hp-dialog-intensity').fill('50');page.get_by_role('button',name='Apply intensity',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
  else:
   page.get_by_role('button',name='Audio mix',exact=True).click();page.locator('#hp-dialog-gain').fill('-6');page.locator('#hp-dialog-pan').fill('-30' if i==1 else '30');page.locator('#hp-dialog-fadein').fill('1/100');page.locator('#hp-dialog-fadeout').fill('1/100');page.get_by_role('button',name='Apply audio',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
   if enhanced and i==1:
    page.get_by_role('button',name='Spatial audio',exact=True).click();page.locator('#hp-dialog-mode').select_option('move');page.locator('#hp-dialog-Startaz').fill('-90');page.locator('#hp-dialog-Endaz').fill('90');page.locator('#hp-dialog-Enddistance').fill('2');page.get_by_role('button',name='Apply spatial audio',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
 page.locator('#hp-captions').click();dialog=page.locator('#hp-caption-dialog');expect(dialog).to_be_visible()
 dialog.get_by_role('button',name='Add cue',exact=True).click();dialog.get_by_label('Caption text').fill('MIXED EDIT');dialog.get_by_label('Start (seconds)',exact=True).fill('1/30');dialog.get_by_label('End (seconds)',exact=True).fill('1/6');dialog.get_by_role('button',name='Apply caption',exact=True).click();expect(dialog.locator('.hp-caption-cue')).to_have_count(1,timeout=10000);dialog.get_by_role('button',name='Close',exact=True).click()
 if preview:
  page.locator('#hp-frame').fill('3');page.locator('#hp-go').click()
  with page.expect_response(lambda r:r.url.endswith('/api/high/program-frame'),timeout=60000) as pr:page.locator('#hp-program').click()
  response=pr.value;assert response.ok,response.status
  image=page.locator('#hp-program-image');expect(image).to_be_visible(timeout=15000)
  assert image.evaluate('(e)=>e.complete&&e.naturalWidth===960&&e.naturalHeight===540'),image.evaluate('(e)=>({w:e.naturalWidth,h:e.naturalHeight})')
  assert hashlib.sha256(response.body()).hexdigest()==response.headers['x-cut-frame-sha256'] and response.headers['x-cut-frame']=='3'
  page.screenshot(path=str(root/'program-preview.png'),full_page=True)
  page.locator('#hp-frame').fill('4');page.locator('#hp-go').click();expect(image).not_to_be_visible()
  page.locator('#hp-source-mode').click()
 expect(page.locator('#hp-export')).to_be_enabled(timeout=10000);page.locator('#hp-export').click();expect(page.locator('#hp-download')).to_be_visible(timeout=90000)
 r=page.request.get(url.split('/?')[0]+'/api/high/jobs/current');assert r.ok;receipt=r.json()['export']
 assert receipt['renderProfile']=='static-composite' and receipt['audio'] and receipt['frames']==6 and receipt['presentedSamples']==9600,receipt
 assert receipt['styled']['activeFrames']==4 and receipt['styled']['visibleFrames']==4 and receipt['mix']['PeakActive']==2,receipt
 if enhanced: assert receipt['mix']['spatialContributions']==9600,receipt
 if lutpath: assert len(receipt['luts'])==1 and receipt['luts'][0]['intensityPermille']==500 and receipt['luts'][0]['sourceSha256']==hashlib.sha256(pathlib.Path(lutpath).read_bytes()).hexdigest(),receipt
 with page.expect_download(timeout=10000) as dl:page.locator('#hp-download').click()
 dl.value.save_as(str(root/'mixed.mp4'));assert hashlib.sha256((root/'mixed.mp4').read_bytes()).hexdigest()==receipt['sha256']
 page.screenshot(path=str(root/'mixed-edit.png'),full_page=True);page.reload();expect(page.locator('#hp-download')).to_be_visible();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(3);page.set_viewport_size({'width':360,'height':800});assert page.locator('html').evaluate('(e)=>e.scrollWidth <= window.innerWidth+1');page.screenshot(path=str(root/'mixed-mobile.png'),full_page=True);assert not errors,errors
 receipt.pop('downloadUrl',None);receipt.pop('workspaceId',None);receipt.pop('revisionId',None);receipt.pop('captionRevisionId',None);print('PASS motion/spatial='+str(enhanced)+': exact 6-frame composite with normalized MP3 and WAV mixed stereo 9600 pairs, 4 styled caption frames, source preview, verified download and reload',json.dumps(receipt))
 b.close()
