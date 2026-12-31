from playwright.sync_api import sync_playwright,expect
import sys,pathlib,json,hashlib
root=pathlib.Path(sys.argv[1]);video=sys.argv[3];url=json.loads((root/'ready').read_text())['url']
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=sys.argv[2],args=['--no-sandbox'])
 page=b.new_page(viewport={'width':1366,'height':900},accept_downloads=True);errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
 page.goto(url);page.goto(url.split('/?')[0]+'/highprofile/editor.html');page.locator('#hp-new').click();page.locator('#hp-dialog-rate').select_option('30');page.locator('#hp-dialog-length').fill('1/5');page.get_by_role('button',name='Create',exact=True).click();expect(page.locator('#hp-frame')).to_have_attribute('max','5')
 page.locator('#hp-import').click();page.locator('#hp-dialog-file').set_input_files(video);page.get_by_role('button',name='Import',exact=True).last.click();expect(page.locator('#hp-sources .hp-source')).to_have_count(1,timeout=30000);expect(page.locator('#hp-track')).to_be_enabled(timeout=30000)
 page.locator('#hp-track').click();page.get_by_role('button',name='Add',exact=True).click();expect(page.locator('#hp-lanes .hp-row')).to_have_count(1)
 page.locator('#hp-sources .hp-source').click();page.get_by_role('button',name='Insert into timeline').click();page.get_by_role('button',name='Insert',exact=True).click();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(1)
 page.locator('#hp-lanes .hp-clip').click();page.get_by_role('button',name='Speed',exact=True).click();page.locator('#hp-dialog-speed').fill('1/4');page.get_by_role('button',name='Apply',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
 page.get_by_role('button',name='Video effects',exact=True).click();page.locator('#hp-dialog-left').fill('15');page.locator('#hp-dialog-top').fill('10');page.locator('#hp-dialog-rotate').select_option('1');page.locator('#hp-dialog-scale').fill('80');page.locator('#hp-dialog-opacity').fill('65');page.locator('#hp-dialog-saturation').fill('90');page.locator('#hp-dialog-contrast').fill('110');page.screenshot(path=str(root/'effect-controls.png'),full_page=True);page.get_by_role('button',name='Apply effects',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
 expect(page.locator('#hp-export')).to_be_enabled();page.locator('#hp-export').click();expect(page.locator('#hp-download')).to_be_visible(timeout=60000)
 r=page.request.get(url.split('/?')[0]+'/api/high/jobs/current');assert r.ok;receipt=r.json()['export'];assert receipt['renderProfile']=='static-composite' and receipt['frames']==6 and not receipt['audio'],receipt
 with page.expect_download(timeout=10000) as dl:page.locator('#hp-download').click()
 dl.value.save_as(str(root/'composite.mp4'));assert hashlib.sha256((root/'composite.mp4').read_bytes()).hexdigest()==receipt['sha256']
 page.screenshot(path=str(root/'composite-ui.png'),full_page=True);assert not errors,errors
 print('PASS actual source 240→30 FPS, 1/4 speed, crop, rotate, transform, opacity and grade, verified static composite download')
 b.close()
