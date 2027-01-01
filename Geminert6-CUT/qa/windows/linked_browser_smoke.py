"""Portable Linked Edit Room browser qualification on real synthetic A/V.

The Go fixture uses an explicitly test-only local filesystem adapter and
test-only bridge to the actual shared paired mux/PCM/RGB-proof functions,
plus actual paired media discovery/journal/Room HTTP surface. Download bytes are independently decoded.
This is not native Windows protected storage, installed launcher or hardware.
"""
from array import array
import hashlib
import json
import math
from pathlib import Path
import subprocess
import sys
import tempfile
from playwright.sync_api import sync_playwright, expect
from trim_browser_smoke import neighboring_origin


def decode(ff, file, kind):
    cmd=[ff,"-hide_banner","-loglevel","error","-nostdin","-threads","2","-filter_threads","1",
         "-protocol_whitelist","file,pipe","-format_whitelist","mov","-f","mov",
         "-enable_drefs","0","-use_absolute_path","0","-i",str(file)]
    if kind=="picture":
        cmd+=["-map","0:v:0","-an","-vf","scale=2:2:flags=area","-pix_fmt","rgb24","-fps_mode","passthrough","-threads","1","-f","rawvideo","pipe:1"]
    else:
        cmd+=["-map","0:a:0","-vn","-c:a","pcm_s16le","-f","s16le","pipe:1"]
    with subprocess.Popen(cmd,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL) as proc:
        try:
            data=proc.stdout.read((1<<20)+1)
            assert len(data)<=1<<20,"independent decoder fixture bound"
            assert proc.wait(timeout=20)==0,"independent decoder failed"
            return data
        finally:
            if proc.poll() is None:
                proc.kill();proc.wait(timeout=5)


def oracle(config, output, first, end):
    ff=config["ffmpeg"]
    a,b=decode(ff,config["source"],"picture"),decode(ff,output,"picture")
    frames=end-first
    assert len(a)==48*12 and len(b)==frames*12
    assert all(abs(got-want)<=3 for got,want in zip(b,a[first*12:end*12])),"picture ordinal differs"
    raw=decode(ff,config["source"],"audio")
    out=decode(ff,output,"audio")
    pairs=frames*1600
    assert len(out)==4*((pairs+1023)//1024)*1024 and len(raw)>=end*1600*4
    source=array("h");source.frombytes(raw)
    rendered=array("h");rendered.frombytes(out)
    if sys.byteorder!="little":
        source.byteswap();rendered.byteswap()
    for f in range(frames):
        for ch in range(2):
            from_source=(first+f)*3200+ch;from_out=f*3200+ch
            x=source[from_source:from_source+3200:2]
            y=rendered[from_out:from_out+3200:2]
            xx=sum(v*v for v in x);yy=sum(v*v for v in y);xy=sum(u*v for u,v in zip(x,y))
            assert xx and yy and xy/math.sqrt(xx*yy)>=.96,f"stereo channel/ordinal drift {f}/{ch}"


def run(c):
    origin=c["origin"]
    with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
        browser=pw.chromium.launch(executable_path=c["chrome"],headless=True,args=["--disable-background-networking","--disable-dev-shm-usage"])
        context=browser.new_context(viewport={"width":1200,"height":900},accept_downloads=True,reduced_motion="reduce")
        p=context.new_page();errors=[];blocked=[];downloads=[]
        p.on("pageerror",lambda _:errors.append("unexpected JS error"))
        p.on("download",lambda event:downloads.append(event.suggested_filename))
        with neighboring_origin() as (neighbor,observed):
            context.route("**/*",lambda route:route.continue_() if any(route.request.url.startswith(x)for x in (origin+"/",neighbor+"/","data:"))else(blocked.append("external request"),route.abort())[-1])
            p.goto(c["url"],wait_until="domcontentloaded")
            expect(p.get_by_role("heading",name="Keep every beat in sync.")).to_be_visible()
            expect(p.locator("#status")).to_contain_text("Create or open")
            assert p.url==origin+"/" and not context.cookies()
            assert p.evaluate("sessionStorage.getItem('cut.linked.session.v1')?.length===43 && sessionStorage.getItem('cut.trim.session.v1')===null && sessionStorage.getItem('cut.effects.session.v1')===null")
            p.evaluate("(url)=>{const a=document.createElement('a');a.id='neighbor';a.href=url+'/';a.textContent='Synthetic neighbor';document.body.append(a)}",neighbor)
            p.locator("#neighbor").click();p.wait_for_load_state("domcontentloaded")
            assert observed and not any(observed),"origin leak"
            assert p.evaluate("sessionStorage.getItem('cut.linked.session.v1')===null")
            assert p.evaluate("(url)=>fetch(url+'/pilot/state',{credentials:'include'}).then(()=>false,()=>true)",origin)
            p.goto(origin+"/",wait_until="domcontentloaded")
            expect(p.locator("#status")).to_contain_text("Create or open")
            p.locator("#name").fill("Linked synthetic stereo room");p.locator("#create").click()
            expect(p.locator("#current")).to_contain_text("Linked synthetic stereo room")
            p.locator("#file").set_input_files(c["source"])
            expect(p.locator("#source")).to_contain_text("48 frames",timeout=30000)
            expect(p.locator("#source")).to_contain_text("76,800 stereo pairs")
            p.locator("#first").fill("3");p.locator("#last").fill("3");expect(p.locator("#save")).to_be_disabled()
            p.locator("#last").fill("43")
            expect(p.locator("#duration")).to_have_text("40");expect(p.locator("#samples")).to_have_text("64,000")
            expect(p.locator("#render")).to_be_disabled()
            p.locator("#save").click();expect(p.locator("#saved-state")).to_have_text("Saved linked trim")
            saved=p.evaluate("api('/pilot/state')")
            assert saved["in"]==3 and saved["end"]==43 and saved["samples"]==64000 and saved["channels"]==2
            p.reload(wait_until="domcontentloaded");expect(p.locator("#saved-state")).to_have_text("Saved linked trim")
            expect(p.locator("#samples")).to_have_text("64,000")
            if c.get("screen"):
                p.screenshot(path=c["screen"],full_page=True,animations="disabled")

            def render_and_save(first,end,name,check_forgery=False):
                expect(p.locator("#render")).to_be_enabled();p.locator("#render").click()
                expect(p.locator("#download")).to_be_visible(timeout=60000)
                proof=p.evaluate("api('/pilot/jobs').then(j=>j.export)")
                assert proof["audio"] is True and proof["presentedSamples"]==(end-first)*1600 and proof["frames"]==end-first
                # A silent or misaligned proof must never expose a download.
                p.evaluate("proof=>{const b=structuredClone(proof);b.audio=false;receipt(b)}",proof)
                expect(p.locator("#download")).to_be_hidden()
                p.evaluate("proof=>{const b=structuredClone(proof);b.presentedSamples-=1;receipt(b)}",proof)
                expect(p.locator("#download")).to_be_hidden()
                p.evaluate("proof=>receipt(proof)",proof)
                expect(p.locator("#download")).to_be_enabled()
                if check_forgery:
                    old_count=len(downloads)
                    target=origin+proof["downloadUrl"]
                    def wrong_header(route):
                        response=route.fetch()
                        headers=response.headers.copy();headers["x-cut-presented-samples"]="1"
                        route.fulfill(response=response,headers=headers)
                    p.route(target,wrong_header)
                    try:
                        p.locator("#download").click()
                        expect(p.locator("#status")).to_contain_text("sample count changed",timeout=10000)
                        assert len(downloads)==old_count,"incorrect paired header allowed a Blob download"
                    finally:
                        p.unroute(target,wrong_header)
                    expect(p.locator("#download")).to_be_enabled()
                with p.expect_download(timeout=30000) as event:p.locator("#download").click()
                download=event.value;assert download.suggested_filename=="cut-linked-edit.mp4"
                path=Path(tmp)/name;download.save_as(str(path))
                body=path.read_bytes()
                assert len(body)==proof["bytes"] and hashlib.sha256(body).hexdigest()==proof["sha256"]
                oracle(c,path,first,end)
                return proof
            first=render_and_save(3,43,"linked-40.mp4",True)
            p.locator("#first").fill("12");p.locator("#last").fill("28")
            expect(p.locator("#samples")).to_have_text("25,600");expect(p.locator("#saved-state")).to_have_text("Unsaved range")
            expect(p.locator("#render")).to_be_disabled();expect(p.locator("#download")).to_be_hidden()
            p.locator("#save").click();expect(p.locator("#saved-state")).to_have_text("Saved linked trim")
            assert p.evaluate("url=>localRequest(url).then(r=>r.status)",first["downloadUrl"])==404
            second=render_and_save(12,28,"linked-16.mp4")
            assert first["sha256"]!=second["sha256"]
            p.set_viewport_size({"width":390,"height":844});assert p.evaluate("document.documentElement.scrollWidth<=innerWidth")
            p.locator("#name").fill("Another linked test project");p.locator("#create").click()
            expect(p.locator("#current")).to_contain_text("Another linked test")
            assert p.evaluate("url=>localRequest(url).then(r=>r.status)",second["downloadUrl"])==404
            p.locator("#projects").select_option(saved["workspaceId"]);p.locator("#open").click()
            expect(p.locator("#saved-state")).to_have_text("Saved linked trim");expect(p.locator("#samples")).to_have_text("25,600")
            expect(p.locator("#download")).to_be_hidden()
            p.locator("#quit").click();expect(p.locator("#status")).to_contain_text("closed")
            assert p.evaluate("sessionStorage.getItem('cut.linked.session.v1')===null")
            assert len(downloads)==2 and not errors and not blocked and not context.cookies()
        browser.close()
    print("Actual portable Chromium Linked Room + actual shared portable paired encode/proof fixtures: 40-frame/64,000 and 16-frame/25,600 stereo sample-pair downloads; independent 672 visual markers and 112 per-frame stereo correlations, actual file selection, linked save/reload, dirty/forged-silent/wrong-sample/header/stale refusal, origin isolation, scope/reopen and narrow layout. No native Windows renderer/installed-app claim.")


if __name__=="__main__":
    run(json.load(sys.stdin))
