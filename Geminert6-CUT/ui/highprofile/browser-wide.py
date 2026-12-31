from playwright.sync_api import sync_playwright,expect
import sys,pathlib,json,hashlib
root=pathlib.Path(sys.argv[1]);url=json.loads((root/'ready').read_text())['url'];video,audio,lut=sys.argv[3:6];size=sys.argv[6] if len(sys.argv)>6 else '3840x2160';styled='--styled' in sys.argv;canonical='--canonical' in sys.argv;w,h=map(int,size.split('x'))
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=sys.argv[2],args=['--no-sandbox']);page=b.new_page(viewport={'width':1366,'height':900},accept_downloads=True);errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
 page.goto(url);page.goto(url.split('/?')[0]+'/highprofile/editor.html')
 page.locator('#hp-new').click();page.locator('#hp-dialog-size').select_option(size);page.locator('#hp-dialog-rate').select_option('240');page.locator('#hp-dialog-length').fill('1/20');page.get_by_role('button',name='Create',exact=True).click();expect(page.locator('#hp-frame')).to_have_attribute('max','11')
 for i,(kind,path) in enumerate([('video',video),('audio',audio)]):
  page.locator('#hp-import').click();page.locator('#hp-dialog-kind').select_option('audio-normalized' if canonical and kind=='audio' else kind);page.locator('#hp-dialog-file').set_input_files(path);page.get_by_role('button',name='Import',exact=True).last.click();expect(page.locator('#hp-sources .hp-source')).to_have_count(i+1,timeout=30000);expect(page.locator('#hp-track')).to_be_enabled(timeout=30000)
  page.locator('#hp-track').click();page.locator('#hp-dialog-kind').select_option(kind);page.get_by_role('button',name='Add',exact=True).click()
  page.locator('#hp-sources .hp-source').nth(i).click();page.get_by_role('button',name='Insert into timeline').click();page.get_by_role('button',name='Insert',exact=True).click();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(i+1)
 page.locator('#hp-lanes .hp-clip').first.click();page.get_by_role('button',name='Video effects',exact=True).click();page.locator('#hp-dialog-scale').fill('80');page.get_by_role('button',name='Apply effects',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
 page.get_by_role('button',name='Import color LUT',exact=True).click();page.locator('#hp-dialog-file').set_input_files(lut);page.locator('#hp-dialog-intensity').fill('30');page.get_by_role('button',name='Import and apply LUT',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
 page.get_by_role('button',name='Motion presets',exact=True).click();page.locator('#hp-dialog-preset').select_option('zoom');page.get_by_role('button',name='Apply motion',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
 page.locator('#hp-lanes .hp-clip').nth(1).click();page.get_by_role('button',name='Spatial audio',exact=True).click();page.locator('#hp-dialog-mode').select_option('static');page.locator('#hp-dialog-Startaz').fill('65');page.get_by_role('button',name='Apply spatial audio',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
 if styled:
  page.locator('#hp-captions').click();dialog=page.locator('#hp-caption-dialog');expect(dialog).to_be_visible();dialog.get_by_role('button',name='Add cue',exact=True).click();dialog.get_by_label('Caption text').fill('UHD spatial edit');dialog.get_by_label('Start (seconds)',exact=True).fill('1/120');dialog.get_by_label('End (seconds)',exact=True).fill('1/40');dialog.get_by_role('button',name='Apply caption',exact=True).click();expect(dialog.locator('.hp-caption-cue')).to_have_count(1);dialog.get_by_role('button',name='Close',exact=True).click()
 expect(page.locator('#hp-export')).to_be_enabled(timeout=15000);page.locator('#hp-export').click();expect(page.locator('#hp-download')).to_be_visible(timeout=150000)
 rec=page.request.get(url.split('/?')[0]+'/api/high/jobs/current').json()['export'];assert rec['frames']==12 and rec['width']==w and rec['height']==h and rec['frameRate']['numerator']==240 and rec['presentedSamples']==2400 and rec['mix']['spatialContributions']==2400,rec
 assert rec['stream']['ReferencePasses']==3 and rec['stream']['ComparedFrames']==24 and len(rec['luts'])==1,rec
 if canonical: assert rec['streamedPcm'],rec
 if styled: assert rec['styled']['activeFrames']==4 and rec['styled']['visibleFrames']==4 and rec['stream']['StyledComparedFrames']==24,rec
 with page.expect_download(timeout=10000) as dl:page.locator('#hp-download').click()
 dl.value.save_as(str(root/'wide.mp4'));assert hashlib.sha256((root/'wide.mp4').read_bytes()).hexdigest()==rec['sha256'];assert not errors,errors
 for key in ['downloadUrl','workspaceId','revisionId','captionRevisionId']:rec.pop(key,None)
 print('PASS real browser wide streamed UHD240 composited effects, LUT, spatial stereo A/V and verified download',json.dumps(rec))
 b.close()
