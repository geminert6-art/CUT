"""Actual CUT local-host accessibility/keyboard smoke, no mock API or network.

Supply separately downloaded official axe-core 4.10.3 QA asset; this test
validates the pinned SHA-256 and copies it only to a disposable UI directory.
It never enters production distribution. Run on synthetic original footage.
Uses equivalent 200%-scale CSS reflow, not actual operating-system magnification.
Not a screen-reader, physical-device, or WCAG certification test.
"""
import argparse, array, hashlib, importlib.util, json, pathlib, select, shutil, subprocess, tempfile, time, wave
from playwright.sync_api import sync_playwright, expect
ROOT=pathlib.Path(__file__).resolve().parents[1]
ap=argparse.ArgumentParser()
for k in ('host','chrome','out','axe'):ap.add_argument('--'+k,required=True)
a=ap.parse_args()
OUT=pathlib.Path(a.out);OUT.mkdir(parents=True,exist_ok=True)
AXE_SHA='880970c081707360e64f34cea25ff91892f5bc95675b0776925b9709dd8a68bb'
assert hashlib.sha256(pathlib.Path(a.axe).read_bytes()).hexdigest()==AXE_SHA
reports={};screens=[];keyboard=[];geometry={};chooserEvidence=[]
def ready(p):expect(p.locator('#saveState')).to_contain_text('Saved locally',timeout=60000)
def data(p):return p.evaluate("fetch('./api/state').then(r=>r.json())")
def seq(p,n):
    expect(p.locator('#revisionLabel')).to_contain_text('REV '+str(n).zfill(2)+' ·',timeout=60000);ready(p)
def tab_to(p,selector,maximum=200):
    for i in range(maximum):
        if p.evaluate("s=>document.activeElement.matches(s)",selector):return i
        p.keyboard.press('Tab')
    raise AssertionError('Keyboard could not reach '+selector)
def act(p,selector):
    keyboard.append({'target':selector,'tabs':tab_to(p,selector)});p.keyboard.press('Enter')
def keyboard_file(p,selector,file,events):
    # Keep the Playwright chooser listener registered for the entire browser
    # context so the interception subscription cannot race keyboard activation.
    tab_to(p,selector);assert p.evaluate("s=>document.activeElement.matches(s)",selector)
    before=len(events)
    p.evaluate("""()=>{window.qaPickerEvents=[];document.addEventListener('click',e=>{if(e.target.matches?.('input[type=file]'))window.qaPickerEvents.push({id:e.target.id,trusted:e.isTrusted,active:navigator.userActivation.isActive})},true)}""")
    p.keyboard.press('Enter')
    deadline=time.monotonic()+8
    while len(events)==before and time.monotonic()<deadline:p.wait_for_timeout(100)
    trusted=p.evaluate("window.qaPickerEvents")
    evidence={'target':selector,'trustedClick':any(e['id']==selector[1:] and e['trusted'] for e in trusted),'chooserEvent':len(events)>before,'key':'Enter'}
    chooserEvidence.append(evidence)
    print('Native keyboard chooser',evidence,flush=True)
    if not evidence['chooserEvent']:
        # The focused native input was directly activated by a genuine
        # keyboard click, but this headless browser did not report its
        # chooser bridge. Continue only with the authorized synthetic file
        # to verify later editor actions; report this limitation, not a
        # successful OS chooser event.
        assert evidence['trustedClick'],trusted
        p.locator(selector).set_input_files(str(file));evidence['syntheticBridgeFallback']=True
    else:events[-1].set_files(str(file))
def audit(p,origin,name):
    if not p.evaluate("typeof axe!=='undefined'"):p.add_script_tag(url=origin+'/qa-axe.js')
    result=p.evaluate("""async()=>await axe.run(document,{runOnly:{type:'tag',values:['wcag2a','wcag2aa','wcag21a','wcag21aa']}})""")
    reports[name]={'passes':len(result['passes']),'violations':[{'id':v['id'],'impact':v['impact'],'nodes':[{'selector':n['target'],'failure':n['failureSummary']} for n in v['nodes']]} for v in result['violations']],'incomplete':[{'id':v['id'],'nodes':[n['target'] for n in v['nodes']]} for v in result['incomplete']]}
    p.screenshot(path=OUT/(name+'.png'),full_page=True)
    screens.append(name)
    print(name, 'passes', reports[name]['passes'],'violations',[(v['id'],len(v['nodes'])) for v in reports[name]['violations']],flush=True)
    (OUT/'accessibility-report.json').write_text(json.dumps({'axeVersion':'4.10.3','axeSHA256':AXE_SHA,'audits':reports,'keyboard':keyboard,'nativeChooser':chooserEvidence,'geometry':geometry},indent=2))
def measure(p,name):
    g=p.evaluate("""()=>({outerWidth:document.documentElement.scrollWidth,viewport:innerWidth,targets:Object.fromEntries(['projectMenu','importMedia','play','showInspector','clipList','zoomOut','zoomIn','save','export','closeInspector'].map(id=>{const e=document.getElementById(id),r=e.getBoundingClientRect();return[id,[Math.round(r.width),Math.round(r.height),!!(r.width&&r.height)]]})),focus:document.activeElement.id})""")
    geometry[name]=g;assert g['outerWidth']<=g['viewport'],g
def attach(browser,url,origin,width=1440,height=900,scale=1,mobile=False):
    ctx=browser.new_context(viewport={'width':width,'height':height},device_scale_factor=scale,is_mobile=mobile,has_touch=mobile,accept_downloads=True,reduced_motion='reduce')
    p=ctx.new_page();p.set_default_timeout(20000);errors=[]
    p.on('pageerror',lambda e:errors.append(str(e)))
    p.on('request',lambda r:errors.append('Unexpected external request') if r.url.startswith(('http:','https:')) and not r.url.startswith(origin+'/') else None)
    p.goto(url,wait_until='domcontentloaded');ready(p);return p,errors
with tempfile.TemporaryDirectory(prefix='cut-a11y-') as tmp,sync_playwright() as pw:
    t=pathlib.Path(tmp);ui=t/'ui';ui.mkdir()
    for path in sorted((ROOT/'ui').rglob('*')):
        if path.is_file() and path.suffix in ('.js','.mjs','.css','.html') and not path.name.endswith('.test.mjs'):
            dest=ui/path.relative_to(ROOT/'ui');dest.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(path,dest);assert path.read_bytes()==dest.read_bytes()
    shutil.copyfile(a.axe,ui/'qa-axe.js')
    spec=importlib.util.spec_from_file_location('cut_fixture',ROOT/'tools/render_fixture.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
    f=m.make_source(t,0)
    proc=subprocess.Popen([a.host,'--workspace',str(t/'storage'),'--ui-dir',str(ui),'--port','0'],cwd=ROOT,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    try:
        for _ in range(180):
            if proc.poll() is not None:raise RuntimeError('QA host exited before readiness')
            if select.select([proc.stdout],[],[],.5)[0]:
                try:r=json.loads(proc.stdout.readline())
                except json.JSONDecodeError:continue
                if r.get('url'):url=r['url'];origin=r['origin'];break
        else:raise RuntimeError('No ready host')
        browser=pw.chromium.launch(executable_path=a.chrome,headless=True,args=['--disable-dev-shm-usage','--disable-background-networking','--no-first-run','--no-sandbox'])
        try:
            p,errors=attach(browser,url,origin);choosers=[];p.on('filechooser',lambda c:choosers.append(c))
            p.on('request',lambda r: print('Observed genuine editor action',r.post_data_json.get('action',''),flush=True) if r.method=='POST' and r.url.endswith('/api/edit') else None)
            audit(p,origin,'desktop-empty')
            # Keyboard-only actual import: select with keyboard, then use the
            # Playwright file chooser bridge (native OS chooser untested).
            initial=data(p)['snapshot']['sequence'];act(p,'#emptyImport');expect(p.locator('#modalTitle')).to_have_text('Choose how to import')
            audit(p,origin,'desktop-import-dialog')
            assert tab_to(p,'#modalBody .modal-options>button.option:first-child')<100;assert p.evaluate("document.activeElement.textContent.includes('Import as-is')")
            p.keyboard.press('Enter');expect(p.locator('#mediaPicker')).to_be_visible();tab_to(p,'#mediaPicker')
            audit(p,origin,'desktop-native-video-picker')
            keyboard_file(p,'#mediaPicker',f,choosers);seq(p,initial+1);expect(p.locator('#modal')).not_to_be_visible()
            expect(p.locator('#previewEmpty')).not_to_be_visible(timeout=40000)
            n=data(p)['plan']['frames'];assert n==120
            audit(p,origin,'desktop-editing');measure(p,'desktop-editing')
            act(p,'#clipList');expect(p.locator('#modalTitle')).to_have_text('Choose timeline clip')
            p.keyboard.type('A.mov');audit(p,origin,'desktop-clip-search')
            act(p,'.clip-picker-list button');expect(p.locator('#modal')).not_to_be_visible()
            act(p,'#play');p.wait_for_timeout(220);act(p,'#play')
            tab_to(p,'#ruler');p.keyboard.press('Home');p.keyboard.press('PageDown')
            assert p.locator('#ruler').get_attribute('aria-valuenow')=='30'
            p.keyboard.press('s');seq(p,initial+2);assert len(data(p)['document']['clips'])==2 and data(p)['plan']['frames']==n
            # Selection may have re-rendered; return explicitly by tab traversal.
            tab_to(p,'#trimStart');p.keyboard.press('Control+a');p.keyboard.type('3');
            print('Before trim',data(p)['snapshot']['sequence'],p.locator('#trimStart').input_value(),p.locator('#trimEnd').input_value(),flush=True)
            act(p,'#applyTrim');p.wait_for_timeout(1000);print('After trim',data(p)['snapshot']['sequence'],data(p)['plan']['frames'],flush=True);seq(p,initial+3);assert data(p)['plan']['frames']==n-3
            assert p.evaluate("document.activeElement.id")=='applyTrim','Keyboard focus lost after actual edit'
            p.keyboard.press('Control+z');seq(p,initial+4);assert data(p)['plan']['frames']==n
            p.keyboard.press('Control+Shift+z');seq(p,initial+5);assert data(p)['plan']['frames']==n-3
            p.keyboard.press('Control+k');expect(p.locator('.cut-deck-dialog')).to_be_visible();p.keyboard.type('undo last edit')
            audit(p,origin,'desktop-command-palette')
            p.keyboard.press('Enter');seq(p,initial+6);assert data(p)['plan']['frames']==n
            visible=data(p)['snapshot']['revisionId']
            expected=p.evaluate("r=>fetch('./api/document?revisionId='+r).then(r=>r.text())",visible)
            with p.expect_download() as d:p.keyboard.press('Control+s')
            path=OUT/'keyboard-saved.cut.json';d.value.save_as(path);assert path.read_text()==expected
            # Genuine caption and voiceover workspace keyboard path where the
            # corresponding actual host capabilities are advertised.
            if data(p)['capabilities'].get('captions'):
                act(p,'#showCaptions');expect(p.locator('.cut-caption-lane')).to_be_visible(timeout=30000)
                audit(p,origin,'desktop-caption-lane')
                act(p,'.cut-cap-toolbar button.cut-cap-primary')
                tab_to(p,'.cut-cap-textarea');p.keyboard.type('Keyboard caption');p.keyboard.press('Control+Enter')
                expect(p.locator('#captionCount')).to_have_text('1',timeout=30000);ready(p)
                audit(p,origin,'desktop-caption-saved')
                act(p,'#closeCaptions');assert p.evaluate("document.activeElement.id")=='showCaptions'
            if data(p)['capabilities'].get('audioImport'):
                f=t/'keyboard-diagnostic.wav'
                with wave.open(str(f),'wb') as wav:
                    wav.setnchannels(1);wav.setsampwidth(2);wav.setframerate(48000);wav.writeframes(array.array('h',[0]*48000).tobytes())
                before=data(p)['snapshot']['sequence']
                act(p,'#importMedia');expect(p.locator('#modalTitle')).to_have_text('Choose how to import')
                act(p,'#modalBody .modal-options>button.option:nth-child(3)');expect(p.locator('#modalTitle')).to_have_text('Prepare standalone voiceover')
                audit(p,origin,'desktop-audio-import')
                keyboard_file(p,'#audioPicker',f,choosers);seq(p,before+1);expect(p.locator('#audioSourcePanel')).to_be_visible(timeout=30000)
                audit(p,origin,'desktop-audio-source')
                act(p,'#setVoiceover');expect(p.locator('#modalTitle')).to_have_text('Place voiceover')
                audit(p,origin,'desktop-voiceover-dialog');act(p,'#applyVoiceover');seq(p,before+2)
                assert data(p)['document']['voiceover'] and data(p)['plan']['voiceover']
                audit(p,origin,'desktop-voiceover-saved')
            # Audit project menu and export dialog independently.
            act(p,'#projectMenu');expect(p.locator('#modalTitle')).to_have_text('Project workspace');audit(p,origin,'desktop-project-dialog');p.keyboard.press('Escape')
            act(p,'#export');expect(p.locator('#modalTitle')).to_have_text('Export revision');audit(p,origin,'desktop-export-dialog');p.keyboard.press('Escape')
            # Reflow at half CSS viewport with 2x pixel ratio: approximates
            # 200% zoom geometry. Not OS/browser zoom or assistive technology.
            p.set_viewport_size({'width':720,'height':450});cdp=p.context.new_cdp_session(p);cdp.send('Emulation.setDeviceMetricsOverride',{'width':720,'height':450,'deviceScaleFactor':2,'mobile':False});assert p.evaluate('devicePixelRatio')==2;measure(p,'reflow-720x450')
            audit(p,origin,'reflow-720x450');cdp.send('Emulation.clearDeviceMetricsOverride');cdp.detach()
            for w,h in [(320,760),(393,852),(512,852)]:
                p.set_viewport_size({'width':w,'height':h});p.wait_for_timeout(350);measure(p,'phone-'+str(w))
                act(p,'#showInspector');expect(p.locator('#inspectorPanel')).to_be_visible()
                assert p.evaluate("document.activeElement.id")=='inspector'
                measure(p,'phone-inspector-'+str(w))
                audit(p,origin,'phone-inspector-'+str(w))
                # Close button precedes body in normal order; keyboard can
                # reach it via Tab cycling, not via hidden programmatic focus.
                act(p,'#closeInspector');expect(p.locator('#inspectorPanel')).not_to_be_visible();assert p.evaluate("document.activeElement.id")=='showInspector'
                audit(p,origin,'phone-'+str(w))
            assert not errors,errors
            p.context.close()
        finally:browser.close()
    finally:
        proc.terminate()
        try:proc.wait(timeout=10)
        except subprocess.TimeoutExpired:proc.kill();proc.wait()
(OUT/'accessibility-report.json').write_text(json.dumps({'axeVersion':'4.10.3','axeSHA256':AXE_SHA,'audits':reports,'keyboard':keyboard,'nativeChooser':chooserEvidence,'geometry':geometry,'scope':'Headless Chromium actual local host. Keyboard file picker handoff via Playwright, no actual screen reader, no OS zoom or physical device. 720px CSS reflow.'},indent=2))
assert not any(r['violations'] for r in reports.values()),'Review actual axe findings before approval'
print('Actual keyboard/host and responsive workflow passed; automated WCAG 2.0/2.1 A/AA findings=0. Native chooser event coverage: '+str(sum(x['chooserEvent'] for x in chooserEvidence))+'/'+str(len(chooserEvidence))+'. Manual OS file chooser, assistive technology and physical device checks still required.')
