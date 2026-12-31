from playwright.sync_api import sync_playwright,expect
import sys,pathlib,json,hashlib
root=pathlib.Path(sys.argv[1]);url=json.loads((root/'ready').read_text())['url'];paths=sys.argv[3:5]
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=sys.argv[2],args=['--no-sandbox']);page=b.new_page(viewport={'width':1366,'height':900},accept_downloads=True);errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
 page.goto(url);page.goto(url.split('/?')[0]+'/highprofile/editor.html')
 page.locator('#hp-new').click();page.locator('#hp-dialog-length').fill('2/5');page.get_by_role('button',name='Create',exact=True).click();expect(page.locator('#hp-frame')).to_have_attribute('max','11')
 page.locator('#hp-track').click();page.get_by_role('button',name='Add',exact=True).click()
 for i,path in enumerate(paths):
  page.locator('#hp-import').click();page.locator('#hp-dialog-file').set_input_files(path);page.get_by_role('button',name='Import',exact=True).last.click();expect(page.locator('#hp-sources .hp-source')).to_have_count(i+1,timeout=30000);expect(page.locator('#hp-track')).to_be_enabled(timeout=30000)
  page.locator('#hp-frame').fill(str(i*6));page.locator('#hp-go').click();page.locator('#hp-sources .hp-source').nth(i).click();page.get_by_role('button',name='Insert into timeline').click();page.get_by_role('button',name='Insert',exact=True).click();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(i+1)
 page.locator('#hp-lanes .hp-clip').first.click();page.get_by_role('button',name='Crossfade to next clip').click();page.locator('#hp-dialog-duration').fill('1/10');page.get_by_role('button',name='Apply crossfade').click();expect(page.locator('#hp-dialog')).not_to_be_visible();expect(page.locator('.hp-crossfade-zone')).to_have_count(1)
 page.locator('#hp-frame').fill('4');page.locator('#hp-go').click();page.locator('#hp-program').click();img=page.locator('#hp-program-image');expect(img).to_be_visible(timeout=60000)
 rgb=img.evaluate('(e)=>{const c=document.createElement("canvas");c.width=e.naturalWidth;c.height=e.naturalHeight;let x=c.getContext("2d");x.drawImage(e,0,0);return Array.from(x.getImageData(c.width>>1,c.height>>1,1,1).data).slice(0,3)}')
 assert 115<=rgb[0]<=140 and rgb[1]<=8 and 115<=rgb[2]<=140,rgb
 page.screenshot(path=str(root/'crossfade.png'),full_page=True)
 expect(page.locator('#hp-export')).to_be_enabled();page.locator('#hp-export').click();expect(page.locator('#hp-download')).to_be_visible(timeout=90000)
 rec=page.request.get(url.split('/?')[0]+'/api/high/jobs/current').json()['export'];assert rec['frames']==12 and rec['stream']['ComparedFrames']==24,rec
 with page.expect_download() as dl:page.locator('#hp-download').click()
 dl.value.save_as(str(root/'crossfade.mp4'));assert hashlib.sha256((root/'crossfade.mp4').read_bytes()).hexdigest()==rec['sha256']
 page.reload();expect(page.locator('.hp-crossfade-zone')).to_have_count(1);assert not errors,errors
 print('PASS actual red-blue dissolve midpoint RGB',rgb,'UI overlap, program PNG, final verified export, saved revision reload')
 b.close()
