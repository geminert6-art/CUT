from playwright.sync_api import sync_playwright,expect
import sys,pathlib,json,hashlib
root=pathlib.Path(sys.argv[1]);url=json.loads((root/'ready').read_text())['url'];video,sticker=sys.argv[3:5]
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=sys.argv[2],args=['--no-sandbox']);page=b.new_page(viewport={'width':1366,'height':900},accept_downloads=True);errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
 page.goto(url);page.goto(url.split('/?')[0]+'/highprofile/editor.html')
 page.locator('#hp-new').click();page.locator('#hp-dialog-length').fill('1/5');page.get_by_role('button',name='Create',exact=True).click();expect(page.locator('#hp-frame')).to_have_attribute('max','5')
 for i,(kind,path,label) in enumerate([('video',video,'Base'),('image',sticker,'Sticker')]):
  page.locator('#hp-import').click();page.locator('#hp-dialog-kind').select_option(kind);page.locator('#hp-dialog-file').set_input_files(path);page.get_by_role('button',name='Import',exact=True).last.click();expect(page.locator('#hp-sources .hp-source')).to_have_count(i+1,timeout=30000);expect(page.locator('#hp-track')).to_be_enabled(timeout=30000)
  page.locator('#hp-track').click();page.locator('#hp-dialog-name').fill(label);page.get_by_role('button',name='Add',exact=True).click()
  page.locator('#hp-sources .hp-source').nth(i).click()
  if i==1:expect(page.locator('#hp-still-preview')).to_be_visible(timeout=15000)
  page.get_by_role('button',name='Insert into timeline').click();page.locator('#hp-dialog-track').select_option(label=label);page.get_by_role('button',name='Insert',exact=True).click();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(i+1)
 page.locator('#hp-lanes .hp-clip').nth(1).click();page.get_by_role('button',name='Video effects',exact=True).click();page.locator('#hp-dialog-scale').fill('25');page.get_by_role('button',name='Apply effects',exact=True).click();expect(page.locator('#hp-dialog')).not_to_be_visible()
 page.locator('#hp-frame').fill('2');page.locator('#hp-go').click();page.locator('#hp-program').click();img=page.locator('#hp-program-image');expect(img).to_be_visible(timeout=60000)
 colors=img.evaluate('(e)=>{const c=document.createElement("canvas");c.width=e.naturalWidth;c.height=e.naturalHeight;let x=c.getContext("2d");x.drawImage(e,0,0);return [[100,270],[450,270],[515,270]].map(([a,b])=>Array.from(x.getImageData(a,b,1,1).data).slice(0,3))}')
 for clr in colors[:2]:assert clr[0]<8 and clr[1]<8 and clr[2]>240,colors
 assert 115<=colors[2][0]<=140 and colors[2][1]<8 and 115<=colors[2][2]<=140,colors
 page.screenshot(path=str(root/'sticker-preview.png'),full_page=True)
 expect(page.locator('#hp-export')).to_be_enabled();page.locator('#hp-export').click();expect(page.locator('#hp-download')).to_be_visible(timeout=90000)
 rec=page.request.get(url.split('/?')[0]+'/api/high/jobs/current').json()['export'];assert rec['frames']==6 and rec['stream']['ComparedFrames']==12,rec
 with page.expect_download() as dl:page.locator('#hp-download').click()
 dl.value.save_as(str(root/'sticker.mp4'));assert hashlib.sha256((root/'sticker.mp4').read_bytes()).hexdigest()==rec['sha256']
 page.reload();expect(page.locator('#hp-sources .hp-source').nth(1)).to_contain_text('Verified still');assert not errors,errors
 print('PASS actual source PNG alpha over video, independently sampled program frame',colors,'verified whole-output export, saved reload')
 b.close()
