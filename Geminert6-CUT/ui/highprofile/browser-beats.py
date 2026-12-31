from playwright.sync_api import sync_playwright,expect
import sys,pathlib,json
root=pathlib.Path(sys.argv[1]);url=json.loads((root/'ready').read_text())['url'];wav=sys.argv[3]
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=sys.argv[2],args=['--no-sandbox'])
 page=b.new_page(viewport={'width':1366,'height':900},accept_downloads=True);errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
 page.goto(url);page.goto(url.split('/?')[0]+'/highprofile/editor.html')
 page.locator('#hp-new').click();page.locator('#hp-dialog-length').fill('3');page.get_by_role('button',name='Create',exact=True).click();expect(page.locator('#hp-frame')).to_have_attribute('max','89')
 page.locator('#hp-import').click();page.locator('#hp-dialog-kind').select_option('audio');page.locator('#hp-dialog-file').set_input_files(wav);page.get_by_role('button',name='Import',exact=True).last.click();expect(page.locator('#hp-sources .hp-source')).to_have_count(1,timeout=30000);expect(page.locator('#hp-track')).to_be_enabled(timeout=30000)
 page.locator('#hp-track').click();page.locator('#hp-dialog-kind').select_option('audio');page.get_by_role('button',name='Add',exact=True).click()
 page.locator('#hp-sources .hp-source').click();page.get_by_role('button',name='Insert into timeline').click();page.get_by_role('button',name='Insert',exact=True).click();expect(page.locator('#hp-lanes .hp-clip')).to_have_count(1)
 page.locator('#hp-lanes .hp-clip').click()
 with page.expect_response(lambda r:r.url.endswith('/api/high/beat-markers'),timeout=30000) as ar:page.get_by_role('button',name='Find beat markers').click()
 r=ar.value;assert r.ok,(r.status,r.text());v=r.json()
 actual=[m['sample'] for m in v['result']['markers']];expected=[4800+24000*i for i in range(6)]
 assert len(actual)==len(expected) and max(abs(a-e) for a,e in zip(actual,expected))<=4,actual
 expect(page.locator('.hp-beat-tick')).to_have_count(6)
 page.get_by_role('button',name='Next marker').click();assert int(page.locator('#hp-ruler').get_attribute('aria-valuenow'))==3
 page.screenshot(path=str(root/'beat-markers.png'),full_page=True)
 page.reload();page.locator('#hp-lanes .hp-clip').click()
 with page.expect_response(lambda r:r.url.endswith('/api/high/beat-markers')) as ar2:page.get_by_role('button',name='Find beat markers').click()
 assert ar2.value.json()==v;expect(page.locator('.hp-beat-tick')).to_have_count(6);assert not errors,errors
 print('PASS real audio import, 6 exact synthetic onsets',actual,'120 BPM estimate',v['result'].get('tempo'),'visual timeline markers and saved receipt reload')
 b.close()
