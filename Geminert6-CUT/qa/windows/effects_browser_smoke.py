"""Effects Room portable browser contract on actual CPU-rendered synthetic clips.

The Go fixture adapts the verified Linux compositor's receipt to the exact
native HTTP receipt shape solely for browser testing. This is not a Windows
runtime, protected-filesystem or installed-user acceptance result.
"""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
from playwright.sync_api import sync_playwright, expect
from trim_browser_smoke import neighboring_origin


def decode_frames(ffmpeg, file, count, visit):
    # One full frame in memory, no writable media output, exact EOF.
    argv = [ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error",
            "-threads", "2", "-filter_threads", "1", "-i", str(file),
            "-map", "0:v:0", "-an", "-sn", "-dn", "-vf",
            "scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24",
            "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-threads", "1",
            "-f", "rawvideo", "pipe:1"]
    with subprocess.Popen(argv, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL) as proc:
        try:
            for frame in range(count):
                b = proc.stdout.read(1280 * 720 * 3)
                assert len(b) == 1280 * 720 * 3, "short decoded fixture frame"
                visit(frame, b)
            assert proc.stdout.read(1) == b"", "unexpected extra output frame"
            assert proc.wait(timeout=20) == 0, "decoder failed"
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait(timeout=5)


def verify_pixels(config, output, moving, strength):
    values = [[None, None] for _ in range(9)]
    def pixel(b, x, ch):
        return b[(360 * 1280 + x) * 3 + ch]
    def source(frame, b):
        for region, x in enumerate((400, 880)):
            nominal = ((32 + 14 * frame + 12 * region - 16) * 255 + 109) // 219
            c = tuple(pixel(b, x, ch) for ch in range(3))
            assert all(abs(v - nominal) <= 5 for v in c), "wrong source ordinal"
            values[frame][region] = c
    decode_frames(config["ffmpeg"], config["file"], 9, source)
    def output_visit(frame, b):
        left, right = (160 + 80 * frame, 800 + 80 * frame) if moving else (0, 1280)
        positions = (left-24, left+24, left+280, left+360, right-24, right+24) if moving else (24,160,400,800,1000,1256)
        for x in positions:
            region = int(x >= (left + right)//2)
            colors = values[frame+2][region]
            for ch in range(3):
                want = 0
                if left <= x < right:
                    g = colors[ch]
                    want = ((1000-strength)*g+strength*(255-g)+500)//1000 if ch==0 else g
                assert abs(pixel(b,x,ch)-want)<=5, f"wrong portable rendered edit frame={frame}, x={x}, channel={ch}"
    decode_frames(config["ffmpeg"], output, 5, output_visit)


def run(c):
    origin = c["origin"]
    with tempfile.TemporaryDirectory() as scratch, sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=c["chrome"],headless=True,args=["--disable-background-networking","--disable-dev-shm-usage"])
        ctx = browser.new_context(viewport={"width":1200,"height":940}, reduced_motion="reduce", accept_downloads=True)
        p = ctx.new_page(); errors=[]; blocked=[]
        p.on("pageerror",lambda err:errors.append("unexpected script error"))
        with neighboring_origin() as (neighbor,observed):
            ctx.route("**/*",lambda route:route.continue_() if any(route.request.url.startswith(x) for x in (origin+"/",neighbor+"/","data:")) else (blocked.append("unexpected external"),route.abort())[-1])
            p.goto(c["url"],wait_until="domcontentloaded")
            expect(p.get_by_role("heading",name="Shape the scene.")).to_be_visible()
            expect(p.locator("#status")).to_contain_text("Create or open")
            assert p.url==origin+"/" and not ctx.cookies()
            assert p.evaluate("sessionStorage.getItem('cut.effects.session.v1')?.length===43 && sessionStorage.getItem('cut.trim.session.v1')===null")
            p.evaluate("(url)=>{const a=document.createElement('a');a.id='neighbor-test';a.href=url+'/';a.textContent='Synthetic neighbor';document.body.append(a)}",neighbor)
            p.locator("#neighbor-test").click();p.wait_for_load_state("domcontentloaded")
            assert observed and not any(observed),"neighbor observed a capability, cookie or referrer"
            assert p.evaluate("sessionStorage.getItem('cut.effects.session.v1')===null")
            assert p.evaluate("(url)=>fetch(url+'/pilot/state',{credentials:'include'}).then(()=>false,()=>true)",origin)
            p.goto(origin+"/",wait_until="domcontentloaded")
            expect(p.locator("#status")).to_contain_text("Create or open")
            p.locator("#name").fill("Synthetic effects project")
            p.locator("#create").click();expect(p.locator("#current")).to_contain_text("Synthetic effects project")
            p.locator("#file").set_input_files(c["file"])
            expect(p.locator("#source")).to_contain_text("9 frames",timeout=30000)
            expect(p.locator("#render")).to_be_disabled()
            p.locator("#lut").set_input_files(c["lut"])
            expect(p.locator("#lut-state")).to_contain_text("Verified 1D",timeout=10000)
            for name,value in {"first":"2","last":"7","intensity":"75","left":"25","right":"25","x0":"-12.5","x1":"12.5"}.items():
                p.locator("#"+name).fill(value)
            p.locator("#right").fill("75");expect(p.locator("#save")).to_be_disabled();expect(p.locator("#look-warning")).to_contain_text("opposing crop")
            p.locator("#right").fill("25");expect(p.locator("#save")).to_be_enabled()
            expect(p.locator("#render")).to_be_disabled()
            p.locator("#save").click();expect(p.locator("#saved-state")).to_have_text("Saved revision")
            saved=p.evaluate("api('/pilot/state')")
            assert saved["in"]==2 and saved["end"]==7 and saved["look"]["intensity"]==750 and saved["look"]["left"]==250 and saved["look"]["x0"]==-125
            p.reload(wait_until="domcontentloaded");expect(p.locator("#saved-state")).to_have_text("Saved revision")
            expect(p.locator("#intensity")).to_have_value("75");expect(p.locator("#x0")).to_have_value("-12.5")
            if c.get("screenshot"):
                p.screenshot(path=c["screenshot"],full_page=True,animations="disabled")
            def render_and_download(moving,strength,name):
                expect(p.locator("#render")).to_be_enabled();p.locator("#render").click()
                expect(p.locator("#download")).to_be_visible(timeout=60000)
                proof=p.evaluate("api('/pilot/jobs').then(j=>j.export)")
                assert proof["frames"]==5 and proof["luts"][0]["intensityPermille"]==strength
                # Reject deliberately changed grade in an otherwise valid
                # proof, without requesting or exposing a Blob.
                p.evaluate("""proof=>{const bad=structuredClone(proof);bad.luts[0].intensityPermille=1;receipt(bad)}""",proof)
                expect(p.locator("#download")).to_be_hidden()
                p.evaluate("proof=>receipt(proof)",proof)
                expect(p.locator("#download")).to_be_enabled()
                with p.expect_download(timeout=30000) as event:
                    p.locator("#download").click()
                download=event.value
                assert download.suggested_filename=="cut-effects.mp4"
                file=Path(scratch)/name;download.save_as(str(file))
                data=file.read_bytes()
                assert len(data)==proof["bytes"] and hashlib.sha256(data).hexdigest()==proof["sha256"]
                verify_pixels(c,file,moving,strength)
                return proof
            first=render_and_download(True,750,"graded-moving.mp4")
            p.locator("#intensity").fill("100");p.locator("#reset-crop").click();p.locator("#reset-motion").click()
            expect(p.locator("#saved-state")).to_contain_text("Unsaved")
            expect(p.locator("#download")).to_be_hidden();expect(p.locator("#render")).to_be_disabled()
            p.locator("#save").click();expect(p.locator("#saved-state")).to_have_text("Saved revision")
            assert p.evaluate("path=>localRequest(path).then(r=>r.status)",first["downloadUrl"])==404
            second=render_and_download(False,1000,"whole-frame.mp4")
            assert first["sha256"]!=second["sha256"]
            # Verify a narrow mobile-width layout without claiming Android
            # support. The Windows browser surface must also remain readable.
            p.set_viewport_size({"width":390,"height":844})
            assert p.evaluate("document.documentElement.scrollWidth<=innerWidth")
            p.locator("#name").fill("Separate project");p.locator("#create").click()
            expect(p.locator("#current")).to_contain_text("Separate project")
            assert p.evaluate("path=>localRequest(path).then(r=>r.status)",second["downloadUrl"])==404
            p.locator("#projects").select_option(saved["workspaceId"]);p.locator("#open").click()
            expect(p.locator("#saved-state")).to_have_text("Saved revision")
            expect(p.locator("#intensity")).to_have_value("100")
            expect(p.locator("#download")).to_be_hidden()
            p.locator("#quit").click();expect(p.locator("#status")).to_contain_text("closed")
            assert p.evaluate("sessionStorage.getItem('cut.effects.session.v1')===null")
            assert not errors and not blocked and not ctx.cookies()
        browser.close()
    print("Actual portable Chromium/file-picker/CPU compositor fixture: selected 1D LUT + crop/motion + full-frame grade, two exact downloaded 720p30 files and 180 independent RGB checks; origin isolation, changed LUT receipt refusal, stale tokens, journal reload, dirty-state and narrow layout passed. Native Windows room and installation NOT qualified by this test.")


if __name__=="__main__":
    run(json.load(sys.stdin))
