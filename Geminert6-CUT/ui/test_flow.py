"""CUT integrated UI regression against an actual authenticated local Go host.
Uses only separately generated original synthetic test videos (no private media).
No mock API, no external network or persisted authentication token.
"""
import argparse,contextlib,hashlib,importlib.util,json,pathlib,re,select,subprocess,tempfile,time
from playwright.sync_api import sync_playwright,expect
ROOT=pathlib.Path(__file__).resolve().parents[1]
parser=argparse.ArgumentParser()
parser.add_argument('--host',required=True);parser.add_argument('--chrome',required=True);parser.add_argument('--out',required=True)
parser.add_argument('--require-visuals',action='store_true');parser.add_argument('--require-quit',action='store_true');parser.add_argument('--require-packages',action='store_true');parser.add_argument('--require-captions',action='store_true');parser.add_argument('--captions-only',action='store_true');parser.add_argument('--require-companion',action='store_true');parser.add_argument('--require-voiceover',action='store_true');parser.add_argument('--voiceover-only',action='store_true');parser.add_argument('--mobile-only',action='store_true')
args=parser.parse_args();OUT=pathlib.Path(args.out);OUT.mkdir(parents=True,exist_ok=True)

def poll(fn,timeout=20):
    end=time.monotonic()+timeout
    while time.monotonic()<end:
        if fn():return
        time.sleep(.08)
    raise AssertionError('Timed out waiting for observed state')

def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def head(p):return p.evaluate("fetch('./api/state').then(r=>r.json())")
def ready(p):expect(p.locator('#saveState')).to_contain_text('Saved locally',timeout=30000)
def sequence(p):return head(p)['snapshot']['sequence']
def wait_seq(p,n):
    poll(lambda:'REV '+str(n).zfill(2)+' ·' in p.locator('#revisionLabel').inner_text(),30);ready(p)
def clip_count(p,n):expect(p.locator('#videoTrack .clip')).to_have_count(n,timeout=30000)
def choose(p,n):
    b=p.locator('#videoTrack .clip').nth(n);b.click()
    expect(b).to_have_class(re.compile('selected'))
def screenshot(p,name,full=False):
    if name not in ('stale-refused','direct-profile-refused','normalize-consent-refused') and p.locator('#feedback').is_visible() and not p.locator('dialog[open]').count():
        p.locator('#dismissFeedback').click()
    p.wait_for_timeout(250);p.screenshot(path=OUT/(name+'.png'),full_page=full,timeout=15000)
def painted(p):
    # Actually decode a visible colored frame, rather than trusting readyState.
    try:poll(lambda:p.evaluate("""()=>{
      const v=document.querySelector('#preview');if(v.readyState<2||v.videoWidth<1||v.seeking)return false;
      const c=document.createElement('canvas');c.width=4;c.height=4;const g=c.getContext('2d');g.drawImage(v,0,0,4,4);
      const b=g.getImageData(0,0,4,4).data;return b.some((v,i)=>i%4!==3&&v>35);
    }"""),25)
    except AssertionError:
        p.screenshot(path=OUT/'preview-observation-failed.png',full_page=True)
        print('preview failure observed',p.evaluate("""()=>{const v=document.querySelector('#preview');return {readyState:v.readyState,seeking:v.seeking,paused:v.paused,error:v.error?.code,hasSrc:!!v.getAttribute('src'),networkState:v.networkState,visibleHeadline:document.querySelector('#previewHeadline').textContent,monitor:document.querySelector('#monitorHeading').textContent}}"""),flush=True)
        raise
    expect(p.locator('#previewEmpty')).not_to_be_visible(timeout=15000)
    p.wait_for_timeout(220)
def fixture_sources(temp):
    spec=importlib.util.spec_from_file_location('cut_original_fixture',ROOT/'tools/render_fixture.py')
    m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
    a=[m.make_source(temp,i) for i in range(3)]
    # Explicit conversion exercises 24fps in a supported container; direct
    # import must refuse it. Original pixels are generated, not licensed stock.
    f=temp/'conversion-24fps.mp4'
    subprocess.run(['ffmpeg','-hide_banner','-loglevel','error','-nostdin','-n','-threads','2','-f','lavfi','-i','color=c=0x845e40:s=320x180:r=24:d=2','-vf','setsar=1','-c:v','libx264','-pix_fmt','yuv420p','-colorspace','bt709','-color_primaries','bt709','-color_trc','bt709','-video_track_timescale','24000','-an',str(f)],check=True,timeout=90)
    return a,f

@contextlib.contextmanager
def launch_host(workspace):
    proc=subprocess.Popen([args.host,'--workspace',str(workspace),'--ui-dir',str(ROOT/'ui'),'--port','0'],cwd=ROOT,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    try:
        end=time.monotonic()+90
        while time.monotonic()<end:
            if proc.poll() is not None:raise RuntimeError('CUT host exited before readiness: '+proc.stderr.read()[:300])
            if select.select([proc.stdout],[],[],.25)[0]:
                try:
                    data=json.loads(proc.stdout.readline())
                    if data.get('url'):
                        # Secret bootstrap URL is neither printed nor persisted.
                        yield data['url'],data['origin'];return
                except json.JSONDecodeError:pass
        raise RuntimeError('CUT host did not become ready.')
    finally:
        proc.terminate()
        try:proc.wait(timeout=10)
        except subprocess.TimeoutExpired:proc.kill();proc.wait()
def browser_page(browser,url,origin,mobile=False):
    ctx=browser.new_context(viewport={'width':393 if mobile else 1440,'height':852 if mobile else 900},is_mobile=mobile,has_touch=mobile,accept_downloads=True)
    p=ctx.new_page();p.set_default_timeout(13000);errors=[]
    p.on('pageerror',lambda e:errors.append(str(e)))
    p.on('request',lambda r:errors.append('Unexpected external request') if r.url.startswith(('http:','https:')) and not r.url.startswith(origin+'/') else None)
    p.goto(url,wait_until='domcontentloaded');assert '?' not in p.url
    ready(p)
    return p,errors

def choose_import(p,path,normalize=False,assume=False):
    p.locator('#importMedia').click()
    expect(p.locator('#modalTitle')).to_have_text('Choose how to import')
    if normalize:
        if assume:p.locator('#assumeRec709').check()
        name='Prepare editing copy'
    else:name='Import as-is'
    p.get_by_role('button',name=name).click();expect(p.locator('#mediaPicker')).to_be_visible()
    with p.expect_file_chooser() as fc:p.locator('#mediaPicker').click()
    fc.value.set_files(str(path))
def import_ok(p,path,normalize=False,assume=False):
    before=sequence(p);choose_import(p,path,normalize,assume)
    wait_seq(p,before+1);expect(p.locator('#modal')).not_to_be_visible(timeout=30000);painted(p)
def edit(p,selector):
    n=sequence(p);p.locator(selector).click();wait_seq(p,n+1)
def trim(p,index,a,b):
    choose(p,index)
    if not p.locator('#trimStart').is_visible():p.locator('#showInspector').click()
    p.locator('#trimStart').fill(str(a));p.locator('#trimEnd').fill(str(b));edit(p,'#applyTrim')
def exact_download(p,kind,click,name):
    visible=head(p)['snapshot']['revisionId']
    raw=p.evaluate("""u=>fetch(u).then(async r=>{if(!r.ok)throw Error(r.status);return Array.from(new Uint8Array(await r.arrayBuffer()))})""",'/api/'+kind+'?revisionId='+visible)
    with p.expect_download(timeout=20000) as d:click()
    path=OUT/name;d.value.save_as(path);assert path.read_bytes()==bytes(raw)
    return path
def wait_visuals(p):
    if head(p)['capabilities'].get('visuals'):
        expect(p.locator('.clip-film').first).to_be_visible(timeout=60000)
        expect(p.locator('.clip-waveform').first).to_be_visible(timeout=60000)
        # Assert a drawn source sprite and signed audio peaks, not a CSS placeholder.
        assert p.evaluate("""()=>[...document.querySelectorAll('.clip-film,.clip-waveform')].some(c=>Array.from(c.getContext('2d').getImageData(0,0,c.width,c.height).data).some(v=>v>0))""")
    elif args.require_visuals:raise AssertionError('Required actual visual route not advertised')

def stale_flow(p,origin):
    q=p.context.new_page();q.goto(origin+'/',wait_until='domcontentloaded');ready(q)
    req=[];res=[];downloads=[]
    def relevant(u):return '/api/document?' in u or '/api/plan?' in u
    p.on('request',lambda r:req.append(r.url) if relevant(r.url) else None)
    p.on('response',lambda r:res.append((r.url,r.status,r.headers.get('content-disposition'))) if relevant(r.url) else None)
    p.on('download',lambda d:downloads.append(d.suggested_filename))
    def refuse(kind,click,change):
        old=head(p)['snapshot'];change();n=sequence(q);new=head(q)['snapshot'];assert n==old['sequence']+1
        expect(p.locator('#revisionLabel')).to_contain_text(old['revisionId'][-6:])
        before=(len(req),len(res),len(downloads));click()
        expect(p.locator('#feedback')).to_contain_text('Download stopped: the revision changed.')
        wait_seq(p,n);expect(p.locator('#revisionLabel')).to_contain_text(new['revisionId'][-6:])
        p.wait_for_timeout(250);url=origin+'/api/'+kind+'?revisionId='+old['revisionId']
        assert req[before[0]:]==[url];assert res[before[1]:]==[(url,409,None)];assert len(downloads)==before[2]
    def change_gain():
        choose(q,0);q.locator('#gain').fill('-2.5');edit(q,'#applyAudio')
    refuse('document',lambda:p.locator('#save').click(),change_gain)
    screenshot(p,'stale-refused')
    exact_download(p,'document',lambda:p.locator('#save').click(),'post-review-timeline.json')
    p.locator('#export').click()
    def change_trim():
        s=head(q)['document']['clips'][0];rate=30;a=round(s['start']['numerator']/s['start']['denominator']*rate);b=round(s['end']['numerator']/s['end']['denominator']*rate)
        trim(q,0,a+1,b)
    refuse('plan',lambda:p.get_by_role('button',name='Export decision plan').click(),change_trim)
    expect(p.locator('#modal')).not_to_be_visible();p.locator('#export').click()
    exact_download(p,'plan',lambda:p.get_by_role('button',name='Export decision plan').click(),'post-review-plan.json');p.locator('#closeModal').click()
    # All indirect Save paths share the revision binder.
    p.locator('#projectMenu').click()
    exact_download(p,'document',lambda:p.get_by_role('button',name='Save timeline JSON').click(),'project-menu-timeline.json');p.locator('#closeModal').click()
    p.locator('#suiteGuide').click()
    exact_download(p,'document',lambda:p.get_by_role('button',name='Save timeline JSON').click(),'suite-guide-timeline.json');p.locator('#closeModal').click()
    q.close();print('two authenticated pages: stale Save/Plan refused, no attachment/download/retry; explicit byte-identical retries, project and suite menu saves bound',flush=True)

def desktop_flow(p,sources,conversion,origin):
    initial=head(p);assert len(initial['document']['clips'])==len(initial['document']['sources'])==0
    screenshot(p,'desktop-empty')
    # Create a named retained project, then import originals one at a time.
    p.locator('#projectMenu').click();p.locator('#projectName').fill('Alignment study');p.get_by_role('button',name='New project',exact=True).click()
    expect(p.locator('#projectTitle')).to_have_text('Alignment study');expect(p.locator('#modal')).not_to_be_visible();ready(p)
    pid=head(p)['snapshot']['projectId'];assert pid!=initial['snapshot']['projectId']
    for f in sources:import_ok(p,f)
    clip_count(p,3);assert head(p)['plan']['frames']==450
    trim(p,0,15,105);trim(p,2,30,150);assert head(p)['plan']['frames']==360
    choose(p,0);painted(p);wait_visuals(p);screenshot(p,'desktop-editor')
    # Continuous playback crosses an actual source boundary.
    r=p.locator('#ruler');w=r.bounding_box()['width'];r.click(position={'x':round(w*85/360)+1,'y':16})
    p.locator('#play').click();poll(lambda:int(r.get_attribute('aria-valuenow'))>94,15)
    assert 'B.mov' in p.locator('#monitorSource').inner_text();p.locator('#play').click()
    choose(p,0);r=p.locator('#ruler');w=r.bounding_box()['width'];r.click(position={'x':round(w*45/360)+1,'y':16});r.press('ArrowRight')
    n=sequence(p);r.press('s');wait_seq(p,n+1);clip_count(p,4);assert head(p)['plan']['frames']==360
    first=head(p)['document']['clips'][0];end=round(first['end']['numerator']/first['end']['denominator']*30)
    trim(p,0,18,end);assert head(p)['plan']['frames']==357
    cid=head(p)['document']['clips'][0]['id'];edit(p,'#later');assert head(p)['document']['clips'][1]['id']==cid
    p.locator('#muted').check();p.locator('#gain').fill('-3');edit(p,'#applyAudio')
    c=next(c for c in head(p)['document']['clips'] if c['id']==cid);assert c['muted'] and c['gainMilliDb']==-3000
    # Use genuine command palette Undo and toolbar Redo.
    n=sequence(p);p.locator('#commands').click();expect(p.locator('.cut-deck-dialog')).to_be_visible()
    p.locator('.cut-deck-search').fill('Undo last edit');screenshot(p,'desktop-commands')
    p.locator('[data-command-id=undo]').click();wait_seq(p,n+1)
    c=next(c for c in head(p)['document']['clips'] if c['id']==cid);assert not c['muted']
    edit(p,'#redo');assert next(c for c in head(p)['document']['clips'] if c['id']==cid)['muted']
    # Real clip removal leaves media in the bin; reinsertion is a separate edit.
    choose(p,1);edit(p,'#removeClip');clip_count(p,3);assert len(head(p)['document']['sources'])==3
    edit(p,'#undo');clip_count(p,4)
    p.locator('.asset-card').first.click();painted(p);expect(p.locator('#monitorHeading')).to_have_text('Source monitor')
    edit(p,'#insertClip');clip_count(p,5);edit(p,'#undo');clip_count(p,4);assert head(p)['plan']['frames']==357
    choose(p,1);painted(p);screenshot(p,'desktop-edited')
    # Invalid ranges stay local, not a committed revision.
    n=sequence(p);p.locator('#trimStart').fill('99999');p.locator('#applyTrim').click();expect(p.locator('#feedback')).to_contain_text('valid exclusive');assert sequence(p)==n;choose(p,1)
    exact_download(p,'document',lambda:p.locator('#save').click(),'saved.cut.json')
    p.locator('#export').click();exact_download(p,'plan',lambda:p.get_by_role('button',name='Export decision plan').click(),'saved-plan.json');p.locator('#closeModal').click()
    # Real edited exported video. Host independently verifies export.
    p.locator('#export').click();p.get_by_role('button',name='Export MP4').click();expect(p.locator('#modalTitle')).to_have_text('Verified export',timeout=180000)
    receipt=p.locator('.checksum').inner_text().split()[-1]
    with p.expect_download(timeout=20000) as d:p.get_by_role('link',name='Download verified MP4').click()
    video=OUT/'edited-export.mp4';d.value.save_as(video);assert sha(video)==receipt
    probe=json.loads(subprocess.check_output(['ffprobe','-v','error','-count_frames','-show_entries','stream=codec_name,width,height,nb_read_frames,duration,sample_rate,channels','-of','json',str(video)]))
    assert probe['streams'][0]['codec_name']=='h264' and int(probe['streams'][0]['nb_read_frames'])==357
    (OUT/'export-probe.json').write_text(json.dumps(probe,indent=2))
    screenshot(p,'desktop-export');p.locator('#closeModal').click()
    p.locator('#export').click();p.get_by_role('button',name='Export MP4').click();p.get_by_role('button',name='Cancel',exact=True).click();expect(p.locator('#modalTitle')).to_have_text('Export cancelled',timeout=30000);p.locator('#closeModal').click()
    stale_flow(p,origin)
    saved=head(p)['snapshot']['revisionId']
    # New project and explicit prepare-copy import. Direct profile rejection can't mutate it.
    p.locator('#projectMenu').click();p.locator('#projectName').fill('Copy study');p.get_by_role('button',name='New project',exact=True).click();expect(p.locator('#projectTitle')).to_have_text('Copy study');ready(p)
    old=sequence(p);original=sha(conversion);choose_import(p,conversion)
    expect(p.locator('#modalTitle')).to_have_text('Import not completed',timeout=45000);assert sequence(p)==old and len(head(p)['document']['sources'])==0
    screenshot(p,'direct-profile-refused');p.locator('#closeModal').click()
    # This synthetic file's color metadata is not fully specified for the
    # converter. A prepared-copy attempt without consent must remain refused.
    choose_import(p,conversion,True,False)
    expect(p.locator('#modalTitle')).to_have_text('Import not completed',timeout=45000)
    expect(p.locator('#modalBody')).to_contain_text('explicitly confirm Rec.709')
    assert sequence(p)==old and len(head(p)['document']['sources'])==0
    screenshot(p,'normalize-consent-refused');p.locator('#closeModal').click()
    import_ok(p,conversion,True,True);s=head(p);assert s['sources'][0]['prepared'] and s['document']['sources'][0]['video']['width']==1280 and s['plan']['frames']==60 and sha(conversion)==original
    screenshot(p,'prepared-copy')
    # Prior project is retained unchanged; switch back through real project list.
    p.locator('#projectMenu').click();p.locator('.project-row').filter(has_text='Alignment study').click();expect(p.locator('#projectTitle')).to_have_text('Alignment study');ready(p)
    assert head(p)['snapshot']['projectId']==pid and head(p)['snapshot']['revisionId']==saved
    print('desktop: direct import×3, real pixels/cross-cut, exact trim/split/order/audio, command undo/redo, remove/insert, actual verified MP4/cancel, stale pins, project lifecycle and prepared copy passed',flush=True)
    return pid,saved

def mobile_flow(p,sources):
    assert head(p)['document']['clips']==[]
    for f in sources[:2]:import_ok(p,f)
    trim(p,0,15,105);choose(p,0);painted(p)
    if p.locator('#closeInspector').is_visible():p.locator('#closeInspector').click()
    for width,height in [(320,760),(512,852),(393,852)]:
        p.set_viewport_size({'width':width,'height':height})
        poll(lambda:p.evaluate("document.documentElement.scrollWidth<=innerWidth && [...document.querySelectorAll('.clip strong,.clip small')].every(e=>e.scrollWidth<=e.clientWidth+1)"))
    wait_visuals(p);screenshot(p,'phone-editor',True)
    assert p.locator('#showInspector').bounding_box()['height']>=44
    p.locator('#showInspector').tap();poll(lambda:p.evaluate("document.activeElement.id==='inspector'"))
    expect(p.locator('#inspector')).to_be_in_viewport(ratio=.45);screenshot(p,'phone-inspector')
    assert p.locator('#showInspector').get_attribute('aria-expanded')=='true'
    assert p.locator('#inspectorPanel').bounding_box()['height']<=852*.66+2
    n=sequence(p);p.locator('#trimStart').fill('18');p.locator('#applyTrim').tap();wait_seq(p,n+1)
    edit(p,'#undo');assert head(p)['document']['clips'][0]['start']=={'numerator':1,'denominator':2}
    p.locator('#commands').tap();expect(p.locator('.cut-deck-dialog')).to_be_visible();p.locator('.cut-deck-search').fill('fit timeline');screenshot(p,'phone-commands');p.locator('[data-command-id=fit]').tap();expect(p.locator('.cut-deck-dialog')).not_to_be_visible()
    # Non-half-dB edit survives mute-only change.
    s=head(p);cid=s['document']['clips'][0]['id'];result=p.evaluate("a=>fetch('./api/edit',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(a)}).then(r=>r.json())",{'revisionId':s['snapshot']['revisionId'],'action':'audio','clipId':cid,'muted':False,'gainMilliDb':123})
    expected=result['snapshot']['sequence'];p.reload();ready(p);p.locator('#showInspector').click();expect(p.locator('#inspector')).to_contain_text('Saved gain +0.123 dB')
    p.locator('#muted').check();p.locator('#applyAudio').tap();wait_seq(p,expected+1);assert head(p)['document']['clips'][0]['gainMilliDb']==123
    print('mobile: actual file import, painted playback, 320/393 layout/fit labels, 44px inspector focus, touch trim/undo, command palette and exact-gain preservation passed',flush=True)


def package_flow(p,sources,origin):
    import zipfile
    if not head(p)['capabilities'].get('packageExport'):
        if args.require_packages:raise AssertionError('Required package export capability not advertised')
        return
    p.locator('#projectMenu').click();p.locator('#projectName').fill('Package study');p.get_by_role('button',name='New project',exact=True).click();expect(p.locator('#projectTitle')).to_have_text('Package study');ready(p)
    for path in sources:import_ok(p,path)
    source_state=head(p);original_slot=source_state.get('workspaceId') or source_state['snapshot']['projectId']
    choose(p,2);edit(p,'#removeClip');clip_count(p,2);assert len(head(p)['document']['sources'])==3
    wait_visuals(p)
    def pack_menu():
        p.locator('#export').click();p.get_by_role('button',name='Pack editable project').click()
        expect(p.locator('#modalTitle')).to_have_text('Review original media',timeout=30000)
        expect(p.locator('#confirmPack')).to_be_disabled();assert not p.locator('#packConsent').is_checked()
    def download_pack(name):
        p.locator('#packConsent').check();p.locator('#confirmPack').click()
        expect(p.locator('#modalTitle')).to_have_text('Verified project package',timeout=180000)
        expected=p.locator('.checksum').inner_text().split()[-1]
        with p.expect_download(timeout=30000) as d:p.get_by_role('link',name='Download editable .g6project').click()
        path=OUT/name;d.value.save_as(path);assert sha(path)==expected
        with zipfile.ZipFile(path) as z:assert z.testzip() is None;m=json.loads(z.read('project.json'))
        p.locator('#closeModal').click();return path,m
    pack_menu();assert not p.locator('#includeUnused').is_checked();assert p.locator('.pack-asset').count()==3
    expect(p.locator('#modalBody')).to_contain_text('Bytes not included')
    p.locator('#includeUnused').check();expect(p.locator('#modalTitle')).to_have_text('Review original media',timeout=30000)
    expect(p.locator('#modalBody')).not_to_contain_text('Bytes not included')
    assert not p.locator('#packConsent').is_checked()
    p.locator('#includeUnused').uncheck();expect(p.locator('#modalTitle')).to_have_text('Review original media',timeout=30000)
    expect(p.locator('#modalBody')).to_contain_text('Bytes not included')
    screenshot(p,'package-review')
    # Stale preview must not create a package or silently substitute bytes.
    q=p.context.new_page();q.goto(origin+'/',wait_until='domcontentloaded');ready(q)
    trim(q,0,1,120);p.locator('#packConsent').check();n=[];p.on('download',lambda d:n.append(d.suggested_filename));p.locator('#confirmPack').click()
    expect(p.locator('#modalTitle')).to_have_text('Package not completed',timeout=30000);assert not n
    screenshot(p,'package-stale-refused')
    p.get_by_role('button',name='Review package again').click();expect(p.locator('#modalTitle')).to_have_text('Review original media',timeout=30000);assert not p.locator('#packConsent').is_checked()
    package,manifest=download_pack('editable-project.g6project');a=manifest['assets'];assert sum(x['storage']=='embedded' for x in a)==2 and sum(x['storage']=='missing' for x in a)==1
    q.close()
    def import_pkg(path):
        p.locator('#projectMenu').click();p.get_by_role('button',name='Open project package').click()
        expect(p.locator('#modalTitle')).to_have_text('Import editable project')
        with p.expect_file_chooser() as fc:p.locator('#projectPicker').click()
        fc.value.set_files(str(path))
        expect(p.locator('#modal')).not_to_be_visible(timeout=180000);ready(p)
        assert head(p)['imported']
    import_pkg(package);s=head(p);first_slot=s['workspaceId'];first_local_revision=s['snapshot']['revisionId'];assert first_slot!=original_slot
    assert not s['capabilities']['import'] and len(s['document']['sources'])==3 and sum(x['available'] for x in s['sources'])==2
    assert s['snapshot']['projectId']==manifest['projectId'];clip_count(p,2);painted(p)
    screenshot(p,'package-imported')
    count=p.evaluate("fetch('./api/projects').then(r=>r.json()).then(s=>s.projects.length)")
    import_pkg(package);assert head(p)['workspaceId']==first_slot
    assert p.evaluate("fetch('./api/projects').then(r=>r.json()).then(s=>s.projects.length)")==count
    # Preserving imported media selection is explicit and immutable in preview.
    pack_menu();assert p.locator('#includeUnused').is_checked() and p.locator('#includeUnused').is_disabled();p.locator('#closeModal').click()
    def open_slot(id):
        p.locator('#projectMenu').click();p.locator('[data-workspace-id="'+id+'"]').click();expect(p.locator('#modal')).not_to_be_visible();ready(p);assert head(p)['workspaceId']==id
    open_slot(original_slot);trim(p,0,2,120);pack_menu()
    second,manifest2=download_pack('editable-child-project.g6project')
    assert manifest2['projectId']==manifest['projectId'] and manifest2['revisionId']!=manifest['revisionId']
    import_pkg(second);child_state=head(p);second_slot=child_state['workspaceId'];second_local_revision=child_state['snapshot']['revisionId'];assert second_slot not in (original_slot,first_slot)
    open_slot(first_slot);assert head(p)['snapshot']['revisionId']==first_local_revision
    pack_menu();same,m1=download_pack('reopened-first.g6project');assert m1['revisionId']==manifest['revisionId']
    open_slot(second_slot);assert head(p)['snapshot']['revisionId']==second_local_revision
    pack_menu();same,m2=download_pack('reopened-child.g6project');assert m2['revisionId']==manifest2['revisionId']
    print('packages: actual reviewed plaintext originals, include-unused toggle/consent reset, stale preview refusal, verified incomplete package and exact SHA, separate/idempotent retained imported slots and competing revisions passed',flush=True)

def caption_flow(p,sources,origin,temp):
    import_ok(p,sources[0]);tl=head(p)['snapshot']['revisionId'];original_slot=head(p)['workspaceId'];assert head(p)['capabilities']['captions']
    def capstate(page):
        rev=head(page)['snapshot']['revisionId']
        return page.evaluate("r=>fetch('./api/captions?revisionId='+r).then(r=>r.json())",rev)
    def opened(page):
        page.locator('#showCaptions').click();expect(page.locator('#captionPanel')).to_be_visible();expect(page.locator('.cut-caption-lane')).to_be_visible(timeout=30000)
    def change(page,old):
        poll(lambda:capstate(page)['revision']!=old,30);ready(page);return capstate(page)
    opened(p);old=capstate(p)['revision']
    p.get_by_role('button',name='+ Add at playhead').click()
    p.get_by_label('Caption text',exact=True).fill('First shot')
    p.locator('.cut-cap-timefields input').nth(1).fill('00:00:01.000')
    p.get_by_role('button',name='Save caption').click()
    cs=change(p,old);assert cs['track']['cues']==[{'startMs':0,'endMs':1000,'text':'First shot'}]
    expect(p.locator('#captionOverlay')).to_have_text('First shot')
    expect(p.locator('#captionCount')).to_have_text('1')
    p.locator('#captionMonitor').click();screenshot(p,'caption-preview')
    screenshot(p,'caption-editor',True)
    srt=temp/'original-synthetic.srt'
    srt.write_text('1\n00:00:00,000 --> 00:00:01,000\nOpening slate\n\n2\n00:00:02,500 --> 00:00:03,900\nClosing slate\n',encoding='utf8')
    with p.expect_file_chooser() as fc:p.get_by_role('button',name='Import SRT / VTT').click()
    fc.value.set_files(str(srt));expect(p.get_by_role('button',name='Replace caption lane')).to_be_visible();p.get_by_role('button',name='Replace caption lane').click()
    cs=change(p,cs['revision']);assert [c['text'] for c in cs['track']['cues']]==['Opening slate','Closing slate']
    assert head(p)['snapshot']['revisionId']==tl
    for fmt in ('srt','vtt'):
        exact=p.evaluate("a=>fetch('./api/captions/export?revisionId='+a[0]+'&captionRevision='+a[1]+'&format='+a[2]).then(r=>r.text())",[tl,cs['revision'],fmt])
        with p.expect_download() as d:p.get_by_role('button',name='Export '+fmt.upper()).click()
        path=OUT/('caption-sidecar.'+fmt);d.value.save_as(path);assert path.read_text()==exact
    p.locator('#captionUndo').click();undo=change(p,cs['revision']);assert len(undo['track']['cues'])==1
    p.locator('#captionRedo').click();cs=change(p,undo['revision']);assert len(cs['track']['cues'])==2
    q=p.context.new_page();q.goto(origin+'/',wait_until='domcontentloaded');ready(q);opened(q)
    q.locator('#captionUndo').click();new=change(q,cs['revision'])
    got=[];p.on('download',lambda d:got.append(d.suggested_filename));p.get_by_role('button',name='Export VTT').click()
    expect(p.locator('#feedback')).to_contain_text('Caption revision changed',timeout=30000)
    assert not got and new['revision']==capstate(p)['revision']
    q.locator('#captionRedo').click();cs=change(q,new['revision']);q.close()
    p.reload();ready(p);opened(p);expect(p.locator('#captionCount')).to_have_text('2')
    p.locator('#closeCaptions').click();assert p.locator('#showCaptions').get_attribute('aria-expanded')=='false'
    # Timeline cannot shorten beyond the saved caption track.
    choose(p,0);p.locator('#trimEnd').fill('90');p.locator('#applyTrim').click()
    expect(p.locator('#feedback')).to_contain_text('shorten',timeout=30000);assert head(p)['snapshot']['revisionId']==tl
    # Real MP4 with explicit selectable captions, and real omission choice.
    if head(p)['capabilities']['captionMux']:
        for choice,expected_kind in [('Include selectable MP4 captions','subtitle'),('Export video without captions',None)]:
            p.locator('#export').click();p.get_by_role('button',name='Export MP4').click();expect(p.locator('#modalTitle')).to_have_text('Choose caption output')
            p.get_by_role('button',name=choice).click();expect(p.locator('#modalTitle')).to_have_text('Verified export',timeout=180000)
            receipt=p.locator('.checksum').inner_text().split()[-1];suffix='soft' if expected_kind else 'omit'
            with p.expect_download() as d:p.get_by_role('link',name='Download verified MP4').click()
            path=OUT/('caption-'+suffix+'.mp4');d.value.save_as(path);assert sha(path)==receipt
            probe=json.loads(subprocess.check_output(['ffprobe','-v','error','-show_entries','stream=codec_type,codec_name','-of','json',str(path)]))
            types=[x['codec_type'] for x in probe['streams']];assert ('subtitle' in types)==bool(expected_kind)
            (OUT/('caption-'+suffix+'-probe.json')).write_text(json.dumps(probe,indent=2))
            if expected_kind:screenshot(p,'caption-soft-export')
            p.locator('#closeModal').click()
    # Native package v1 explicitly warns saved caption lane not embedded.
    p.locator('#export').click();p.get_by_role('button',name='Pack editable project').click();expect(p.locator('#modalTitle')).to_have_text('Review original media')
    expect(p.locator('#modalBody')).to_contain_text('does not include captions')
    if args.require_companion:
        assert head(p)['capabilities']['captionCompanion']
        p.locator('#packConsent').check();p.locator('#confirmPack').click();expect(p.locator('#modalTitle')).to_have_text('Verified project package',timeout=180000)
        with p.expect_download() as d:p.get_by_role('link',name='Download editable .g6project').click()
        package=OUT/'caption-project.g6project';d.value.save_as(package)
        p.get_by_role('button',name='Create matching caption companion').click();expect(p.locator('#modalTitle')).to_have_text('Bind matching caption companion')
        p.get_by_role('button',name='Create verified companion').click();expect(p.locator('#modalTitle')).to_have_text('Verified caption companion',timeout=180000)
        receipt=p.locator('.checksum').inner_text().split()[-1]
        with p.expect_download() as d:p.get_by_role('link',name='Download verified .g6caption.json').click()
        comp=OUT/'caption-project.g6caption.json';d.value.save_as(comp);assert sha(comp)==receipt
        screenshot(p,'caption-companion');p.locator('#closeModal').click()
        p.locator('#projectMenu').click();p.get_by_role('button',name='Open project package').click()
        with p.expect_file_chooser() as fc:p.locator('#projectPicker').click()
        fc.value.set_files(str(package));expect(p.locator('#modal')).not_to_be_visible(timeout=180000);ready(p);assert head(p)['imported'] and head(p)['captionCount']==0
        opened(p)
        def pick_comp(file):
            p.locator('#captionCompanionImport').click();expect(p.locator('#modalTitle')).to_have_text('Import matching caption companion')
            with p.expect_file_chooser() as fc:p.locator('#companionPicker').click()
            fc.value.set_files(str(file));expect(p.locator('#modalTitle')).to_have_text('Replace saved caption lane?')
            p.get_by_role('button',name='Verify and replace captions').click()
        pick_comp(comp);expect(p.locator('#modal')).not_to_be_visible(timeout=180000);ready(p)
        assert [x['text'] for x in capstate(p)['track']['cues']]==['Opening slate','Closing slate'];assert head(p)['captionCount']==2
        # An edited imported timeline is a different portable revision: old companion must not replace.
        p.locator('#closeCaptions').click();trim(p,0,0,118);before=capstate(p)
        opened(p);pick_comp(comp);expect(p.locator('#modalTitle')).to_have_text('Companion not imported',timeout=180000)
        assert capstate(p)==before;screenshot(p,'caption-companion-mismatch');p.locator('#closeModal').click()
        p.locator('#closeCaptions').click();p.locator('#projectMenu').click();p.locator('[data-workspace-id="'+original_slot+'"]').click();expect(p.locator('#modal')).not_to_be_visible(timeout=30000);ready(p);assert head(p)['snapshot']['revisionId']==tl and head(p)['captionRevision']==cs['revision']
        print('caption companion: actual bound receipt and exact SHA, separate empty imported lane, matching explicit import, mismatched portable revision refused unchanged',flush=True)
    else:p.locator('#closeModal').click()
    p.set_viewport_size({'width':393,'height':852});opened(p);assert p.evaluate('document.documentElement.scrollWidth<=innerWidth')
    screenshot(p,'caption-phone',True);p.locator('#closeCaptions').click()
    expect(p.locator('#captionPanel')).not_to_be_visible();assert p.evaluate("document.activeElement.id")=='showCaptions'
    print('captions: actual add/import/export/undo+redo, stale exact sidecar refusal without download, trim rejection, independent verified soft/omit MP4, explicit package warning and mobile focus passed',flush=True)
    return tl,cs['revision']

def voiceover_flow(p,sources,origin,temp):
    import array,math,wave
    import_ok(p,sources[0]);initial=head(p);assert initial['capabilities']['audioImport'] and initial['capabilities']['voiceover']
    path=temp/'original-voiceover-probe.wav';rate=48000
    # Original nonmusical diagnostic burst; no recorded/licensed material.
    samples=array.array('h',(round(12000*math.sin(2*math.pi*1000*i/rate)) if 36000<=i<48000 else 0 for i in range(rate*3)))
    with wave.open(str(path),'wb') as wav:wav.setnchannels(1);wav.setsampwidth(2);wav.setframerate(rate);wav.writeframes(samples.tobytes())
    requests=[];p.on('request',lambda r:requests.append(r.url))
    p.locator('#importMedia').click();p.get_by_role('button',name='Prepare voiceover copy').click();expect(p.locator('#modalTitle')).to_have_text('Prepare standalone voiceover')
    with p.expect_file_chooser() as fc:p.locator('#audioPicker').click()
    fc.value.set_files(str(path));wait_seq(p,initial['snapshot']['sequence']+1);expect(p.locator('#modal')).not_to_be_visible(timeout=60000)
    s=head(p);audio=s['sources'][-1];assert audio['kind']=='audio' and audio['available'] and audio['prepared'] and len(s['document']['clips'])==1 and s['plan']['frames']==initial['plan']['frames'];assetid=audio['assetId']
    expect(p.locator('#audioSourcePanel')).to_be_visible();expect(p.locator('#sourceAudio')).to_be_visible()
    poll(lambda:p.evaluate("document.querySelector('#sourceAudio').readyState>=2"),30)
    assert not any('/api/visuals/'+assetid in u or '/media/'+assetid+'/sprite' in u for u in requests)
    assert p.locator('#insertClip').is_hidden();expect(p.locator('#setVoiceover')).to_be_enabled()
    screenshot(p,'voiceover-source')
    p.locator('#setVoiceover').click();expect(p.locator('#modalTitle')).to_have_text('Place voiceover')
    assert p.locator('#voiceUnits').input_value()=='seconds';p.locator('#voiceUnits').select_option('samples');p.locator('#voiceStart').fill('24000');p.locator('#voiceEnd').fill('120000');p.locator('#voiceAt').fill('14400');p.locator('#voiceGain').fill('-6')
    screenshot(p,'voiceover-placement');edit(p,'#applyVoiceover')
    expect(p.locator('#modal')).not_to_be_visible();s=head(p);v=s['plan']['voiceover']
    assert (v['sourceStartSample'],v['sourceEndSample'],v['outputStartSample'],v['outputEndSample'],v['gainMilliDb'])==(24000,120000,14400,110400,-6000)
    expect(p.locator('#voiceTrack .voice-clip')).to_be_in_viewport(ratio=.9);painted(p);wait_visuals(p)
    r=p.locator('#ruler');r.press('Home');r.press('PageDown');poll(lambda:p.evaluate("document.querySelector('#voicePreview').readyState>=1 && Math.abs(document.querySelector('#voicePreview').currentTime-1.2)<.2"),30)
    p.locator('#play').click();poll(lambda:p.evaluate("!document.querySelector('#voicePreview').paused && document.querySelector('#voicePreview').readyState>=2"),12)
    expect(p.locator('#previewNote')).to_contain_text('approximate voiceover sync');p.locator('#play').click();assert p.evaluate("document.querySelector('#voicePreview').paused")
    screenshot(p,'voiceover-timeline')
    before=head(p)
    def render(name):
        p.locator('#export').click();p.get_by_role('button',name='Export MP4').click();expect(p.locator('#modalTitle')).to_have_text('Verified export',timeout=180000)
        receipt=p.locator('.checksum').inner_text().split()[-1]
        with p.expect_download() as d:p.get_by_role('link',name='Download verified MP4').click()
        f=OUT/name;d.value.save_as(f);assert sha(f)==receipt;p.locator('#closeModal').click()
        pcm=subprocess.check_output(['ffmpeg','-hide_banner','-loglevel','error','-i',str(f),'-map','0:a:0','-f','s16le','-ac','2','-ar','48000','pipe:1'],timeout=40)
        signal=array.array('h');signal.frombytes(pcm);segment=signal[round(.60*rate)*2:round(.70*rate)*2]
        return math.sqrt(sum(x*x for x in segment)/len(segment))
    mixed=render('voiceover-mixed.mp4');assert mixed>1000
    p.locator('#showVoiceover').click();p.locator('#voiceMuted').check();edit(p,'#applyVoiceover');assert head(p)['document']['voiceover']['muted'];assert not head(p)['plan'].get('voiceover');assert p.locator('#voiceTrack .voice-clip').is_visible()
    muted=render('voiceover-muted.mp4');assert muted<128
    edit(p,'#undo');assert not head(p)['document']['voiceover']['muted']
    p.locator('#showVoiceover').click();p.locator('#clearVoiceover').click();expect(p.locator('#modalTitle')).to_have_text('Clear voiceover?')
    n=sequence(p);p.get_by_role('button',name='Clear voiceover').click();wait_seq(p,n+1);assert not head(p)['document'].get('voiceover') and len(head(p)['document']['sources'])==2
    edit(p,'#undo');assert head(p)['plan']['voiceover']['outputStartSample']==14400
    # Pack and re-open true audio receipt. Standalone source must remain a
    # valid audio player, never a bogus video thumbnail or fabricated waveform.
    p.locator('#export').click();p.get_by_role('button',name='Pack editable project').click();expect(p.locator('#modalTitle')).to_have_text('Review original media')
    p.locator('#packConsent').check();p.locator('#confirmPack').click();expect(p.locator('#modalTitle')).to_have_text('Verified project package',timeout=180000)
    with p.expect_download() as d:p.get_by_role('link',name='Download editable .g6project').click()
    package=OUT/'voiceover-project.g6project';d.value.save_as(package);p.locator('#closeModal').click()
    p.locator('#projectMenu').click();p.get_by_role('button',name='Open project package').click()
    with p.expect_file_chooser() as fc:p.locator('#projectPicker').click()
    fc.value.set_files(str(package));expect(p.locator('#modal')).not_to_be_visible(timeout=180000);ready(p)
    s=head(p);assert s['imported'] and s['plan']['voiceover']['sourceStartSample']==24000 and s['capabilities']['voiceover'] and not s['capabilities']['audioImport']
    p.set_viewport_size({'width':393,'height':852});p.locator('#showVoiceover').click();expect(p.locator('#modalTitle')).to_have_text('Edit voiceover')
    assert p.evaluate('document.documentElement.scrollWidth<=innerWidth');screenshot(p,'voiceover-phone');p.locator('#closeModal').click()
    (OUT/'voiceover-actual-audio-check.json').write_text(json.dumps({'window':'0.60–0.70 s actual decoded PCM16 stereo','mixedRMS':mixed,'mutedRMS':muted,'expectedVoiceoverSamples':[24000,120000,14400,110400],'scope':'Original diagnostic burst, 48k exact plan, browser approximate sync only'},indent=2))
    print('voiceover: selected audio-only preparation/actual player, no video visuals request, exact sample placement/gain, true approximate browser mix, rendered decoded PCM active vs muted, remove/restore, editable package reimport and 393 mobile PASS',flush=True)
    return s['snapshot']['revisionId'],s['workspaceId']

with tempfile.TemporaryDirectory(prefix='cut-ui-qa-') as tempdir,sync_playwright() as pw:
    temp=pathlib.Path(tempdir);sources,conversion=fixture_sources(temp)
    browser=pw.chromium.launch(executable_path=args.chrome,headless=True,args=['--disable-dev-shm-usage','--disable-background-networking','--no-first-run','--no-sandbox'])
    try:
        if not args.captions_only and not args.voiceover_only and not args.mobile_only:
            with launch_host(temp/'desktop') as (url,origin):
                p,errors=browser_page(browser,url,origin)
                pid,rev=desktop_flow(p,sources,conversion,origin)
                assert not errors,errors;p.context.close()
            with launch_host(temp/'desktop') as (url,origin):
                p,errors=browser_page(browser,url,origin);s=head(p)
                if s['snapshot']['projectId']!=pid:
                    p.locator('#projectMenu').click();p.locator('.project-row').filter(has_text='Alignment study').click();expect(p.locator('#projectTitle')).to_have_text('Alignment study');ready(p)
                assert head(p)['snapshot']['revisionId']==rev and len(head(p)['document']['sources'])==3
                if head(p)['capabilities'].get('quit'):
                    p.locator('#projectMenu').click();p.get_by_role('button',name='Quit local editor').click()
                    expect(p.locator('#modalTitle')).to_have_text('Quit local CUT?')
                    p.get_by_role('button',name='Quit local editor').click()
                    poll(lambda:'Host stopped' in p.locator('#saveState').inner_text() or p.locator('#modal').is_visible() and p.locator('#modalTitle').inner_text()=='Work is still running',20)
                    if p.locator('#modal').is_visible() and p.locator('#modalTitle').inner_text()=='Work is still running':
                        screenshot(p,'quit-active-confirmation');p.get_by_role('button',name='Cancel active work and quit').click()
                    expect(p.locator('#saveState')).to_have_text('Host stopped',timeout=20000)
                    expect(p.locator('#projectTitle')).to_have_text('CUT is closed')
                    screenshot(p,'quit-confirmed')
                elif args.require_quit:raise AssertionError('Required actual Quit capability not advertised')
                assert not errors,errors;p.context.close();print('restart reopened exact retained local project revision',flush=True)
            with launch_host(temp/'mobile') as (url,origin):
                p,errors=browser_page(browser,url,origin,True);mobile_flow(p,sources);assert not errors,errors;p.context.close()
            if args.require_packages:
                with launch_host(temp/'package') as (url,origin):
                    p,errors=browser_page(browser,url,origin);package_flow(p,sources,origin);assert not errors,errors;p.context.close()
        if args.mobile_only:
            with launch_host(temp/'mobile') as (url,origin):
                p,errors=browser_page(browser,url,origin,True);mobile_flow(p,sources);assert not errors,errors;p.context.close()
        if args.require_captions or args.captions_only:
            with launch_host(temp/'caption') as (url,origin):
                p,errors=browser_page(browser,url,origin);timelineRev,captionRev=caption_flow(p,sources,origin,temp);assert not errors,errors;p.context.close()
            with launch_host(temp/'caption') as (url,origin):
                p,errors=browser_page(browser,url,origin);assert head(p)['snapshot']['revisionId']==timelineRev and head(p)['captionRevision']==captionRev and head(p)['captionCount']==2;assert not errors,errors;p.context.close();print('restart preserved exact timeline and combined caption revision',flush=True)
        if args.require_voiceover or args.voiceover_only:
            with launch_host(temp/'voiceover') as (url,origin):
                p,errors=browser_page(browser,url,origin);vo_rev,vo_slot=voiceover_flow(p,sources,origin,temp);assert not errors,errors;p.context.close()
            with launch_host(temp/'voiceover') as (url,origin):
                p,errors=browser_page(browser,url,origin);assert head(p)['snapshot']['revisionId']==vo_rev and head(p)['workspaceId']==vo_slot and head(p)['plan']['voiceover']['outputStartSample']==14400;assert not errors,errors;p.context.close();print('restart preserved exact imported voiceover placement',flush=True)
    finally:browser.close()
