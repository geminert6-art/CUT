"""Browser interaction qualification. No screenshots or media leave the computer.
Used by the non-native Linux UI check and by the manual isolated Windows test.
It does not prove the native OS file picker, GPU, or a Windows installer on Linux.
"""
import hashlib, json, os, sys, threading
from http.server import ThreadingHTTPServer, BaseHTTPRequestHandler
from contextlib import contextmanager
from urllib.parse import urlsplit
from playwright.sync_api import sync_playwright, expect
@contextmanager
def neighboring_origin():
    # A fresh local test server, not a real neighboring service. Record only
    # presence/absence of credentials; never store credential/header values.
    observed=[]
    class Neighbor(BaseHTTPRequestHandler):
        def log_message(self,*args):pass
        def do_GET(self):
            observed.append(bool(self.headers.get("Cookie") or self.headers.get("X-CUT-Trim-Session") or self.headers.get("Authorization") or self.headers.get("Referer") or "cut-session" in self.path or "open=" in self.path))
            body=b"<!doctype html><meta charset=utf-8><link rel=icon href=data:,><p>Neighboring test service</p>"
            self.send_response(200);self.send_header("Content-Type","text/html");self.send_header("Content-Length",str(len(body)));self.end_headers();self.wfile.write(body)
    srv=ThreadingHTTPServer(("127.0.0.1",0),Neighbor)
    thread=threading.Thread(target=srv.serve_forever,daemon=True);thread.start()
    try: yield "http://127.0.0.1:"+str(srv.server_port),observed
    finally:srv.shutdown();srv.server_close();thread.join()

def download_contract(p,ctx,origin):
    # This is an explicitly synthetic front-end receipt/HTTP-body fixture.
    # It proves the bounded authenticated blob path and hash/stale refusal,
    # not a Windows renderer, codec, or native download-to-disk gate.
    state=p.evaluate("api('/pilot/state')")
    data=b"synthetic browser verification fixture only"
    path="/high/exports/"+"a"*43
    proof={"downloadUrl":path,"workspaceId":state["workspaceId"],"revisionId":state["revisionId"],"captionRevisionId":state["captionRevisionId"],"captionTrackSha256":"a"*64,"sha256":hashlib.sha256(data).hexdigest(),"bytes":len(data),"frames":state["end"]-state["in"],"width":1280,"height":720,"frameRate":{"numerator":30,"denominator":1},"audio":False}
    headers={"content-type":"video/mp4","content-length":str(len(data)),"x-cut-workspace":proof["workspaceId"],"x-cut-revision":proof["revisionId"],"x-cut-caption-revision":proof["captionRevisionId"],"x-cut-caption-sha256":proof["captionTrackSha256"],"x-cut-output-sha256":proof["sha256"]}
    mode=["ok"]
    requests=[]
    def media(route):
        requests.append(bool(route.request.headers.get("x-cut-trim-session")) and "cookie" not in route.request.headers)
        body=data if mode[0]!="wrong-hash" else b"z"*len(data)
        h={**headers}
        if mode[0]=="bad-scope":h["x-cut-revision"]="bad"
        if mode[0]=="bad-length":h["content-length"]=str(len(data)+1)
        route.fulfill(status=200,headers=h,body=body)
    def jobs(route):route.fulfill(status=200,content_type="application/json",body=json.dumps({"export":proof} if mode[0]!="stale" else {}))
    p.route(origin+path,media);p.route(origin+"/pilot/jobs",jobs)
    try:
        for bad in ({**proof,"bytes":4194305},{**proof,"bytes":0},{**proof,"sha256":"not-a-digest"}):
            p.evaluate("(proof)=>receipt(proof)",bad);expect(p.locator("#download")).to_be_hidden()
        p.evaluate("(proof)=>receipt(proof)",proof)
        with p.expect_download(timeout=10000) as capture:p.locator("#download").click()
        assert capture.value.path().read_bytes()==data,"verified synthetic blob did not match"
        expect(p.locator("#status")).to_contain_text("Verified MP4")
        for mode[0],message in [("wrong-hash","integrity check failed"),("bad-scope","receipt changed"),("bad-length","receipt changed"),("stale","scope changed")]:
            emitted=[];listener=lambda d:emitted.append(True)
            p.on("download",listener)
            try:
                p.evaluate("(proof)=>receipt(proof)",proof)
                p.locator("#download").click();expect(p.locator("#status")).to_contain_text(message)
                expect(p.locator("#quit")).to_be_enabled() # wait for catch refresh to settle before next case
                assert not emitted,"unverified synthetic output downloaded"
            finally:p.remove_listener("download",listener)
        assert len(requests)==5 and all(requests),"download did not use only the origin-bound header"
        print("Synthetic front-end receipt test: verified blob accepted; wrong digest, wrong scope, wrong length, oversized proof and stale result refused. No renderer simulated or certified.")
    finally:
        p.unroute(origin+path,media);p.unroute(origin+"/pilot/jobs",jobs)
        p.evaluate("receipt(null)")

def run(config):
    with sync_playwright() as pw:
        browser=pw.chromium.launch(executable_path=config["chrome"],headless=True,args=["--disable-background-networking","--disable-dev-shm-usage"])
        ctx=browser.new_context(viewport={"width":1100,"height":820},reduced_motion="reduce")
        blocked=[]; errors=[]
        p=ctx.new_page()
        p.on("pageerror", lambda e: errors.append("browser script error"))
        with neighboring_origin() as (neighbor,observed):
            local=config["origin"]
            ctx.route("**/*",lambda route: route.continue_() if any(route.request.url.startswith(url)for url in (local+"/",neighbor+"/","data:")) else (blocked.append("external request"),route.abort())[-1])
            p.goto(config["url"],wait_until="domcontentloaded")
            expect(p.get_by_role("heading",name="A precise little cut.")).to_be_visible()
            expect(p.locator("#status")).to_contain_text("Create or open")
            assert p.url==local+"/" and not ctx.cookies(),"trim left fragment or cookie"
            assert p.evaluate("sessionStorage.getItem('cut.trim.session.v1')?.length===43"),"missing origin-keyed session"
            p.evaluate("(url)=>{const a=document.createElement('a');a.id='qualification-neighbor';a.href=url+'/';a.textContent='Synthetic neighboring origin';document.body.append(a)}",neighbor)
            p.locator("#qualification-neighbor").click()
            p.wait_for_load_state("domcontentloaded")
            assert observed and not any(observed),"neighbor saw credential, referrer, or launch token"
            assert p.evaluate("sessionStorage.getItem('cut.trim.session.v1')===null"),"neighbor storage saw trim credential"
            assert p.evaluate("(url)=>fetch(url+'/pilot/state',{credentials:'include'}).then(()=>false,()=>true)",local),"neighbor could read protected API"
            p.goto(local+"/",wait_until="domcontentloaded")
            expect(p.locator("#status")).to_contain_text("Create or open")
            stranger=ctx.new_page()
            try:
                stranger.goto(local+"/",wait_until="domcontentloaded")
                expect(stranger.locator("#status")).to_contain_text("Open CUT from its local launcher")
                expect(stranger.locator("#create")).to_be_disabled()
            finally:stranger.close()
            ctx.unroute("**/*")
            ctx.route("**/*",lambda route: route.continue_() if route.request.url.startswith(local+"/") or route.request.url.startswith("data:") else (blocked.append("external request"),route.abort())[-1])
            print("Live neighboring loopback origin: no session header/cookie/referrer/launch token, no sessionStorage sharing, protected API unreadable; anonymous tab cannot edit.")
        if selected:=config.get("reopen_project"):
            p.locator("#projects").select_option(selected);p.locator("#open").click()
            expect(p.locator("#status")).to_contain_text("Reopened")
            expect(p.locator("#first")).to_have_value("3");expect(p.locator("#last")).to_have_value("9")
            expect(p.locator("#source")).to_contain_text("12 frames")
            expect(p.locator("#download")).to_be_hidden()
            p.locator("#quit").click();expect(p.locator("#status")).to_contain_text("has closed")
            assert p.evaluate("sessionStorage.getItem('cut.trim.session.v1')===null") and not errors and not blocked,"cold reopen retained credentials or had errors"
            ctx.close();browser.close()
            print("New host/browser session: retained [3,9) exact saved project reopened, no revived download ticket, authenticated quit.")
            return selected
        p.locator("#name").fill("Marker study");p.locator("#create").click()
        expect(p.locator("#current")).to_contain_text("Marker study")
        p.locator("#file").set_input_files(config["file"])
        expect(p.locator("#source")).to_contain_text("12 frames", timeout=60000)
        expect(p.locator("#file")).to_be_disabled()
        p.locator("#first").fill("9");p.locator("#last").fill("3");expect(p.locator("#save")).to_be_disabled()
        p.locator("#first").fill("3");p.locator("#last").fill("9");expect(p.locator("#duration")).to_contain_text("6 frames")
        p.locator("#save").click();expect(p.locator("#status")).to_contain_text("Frame range saved")
        if config.get("screenshot"):p.screenshot(path=config["screenshot"],full_page=True)
        selected=p.locator("#projects").input_value()
        p.reload();p.locator("#projects").select_option(selected);p.locator("#open").click();expect(p.locator("#status")).to_contain_text("Reopened")
        expect(p.locator("#first")).to_have_value("3");expect(p.locator("#last")).to_have_value("9")
        if config.get("native_output"):
            expect(p.locator("#render")).to_be_enabled()
            p.locator("#render").click()
            expect(p.locator("#download")).to_be_visible(timeout=180000)
            with p.expect_download() as d:p.locator("#download").click()
            d.value.save_as(config["native_output"])
            # A cancellation on a separate disposable project must not modify
            # the saved source/trim or make a previous ticket usable again.
            with open(config["native_output"],"rb") as rendered:saved=hashlib.file_digest(rendered,"sha256").hexdigest()
            expect(p.locator("#quit")).to_be_enabled()
            old_ticket=p.evaluate("verified.downloadUrl")
            p.locator("#name").fill("Disposable cancellation");p.locator("#create").click()
            expect(p.locator("#status")).to_contain_text("Project ready")
            expect(p.locator("#download")).to_be_hidden()
            p.evaluate("async()=>{await api('/pilot/source',{...scope(),requestId:crypto.randomUUID(),kind:'video',label:'disposable.mp4',bytes:64});await refresh()}")
            expect(p.locator("#cancel")).to_be_enabled();p.locator("#cancel").click()
            expect(p.locator("#quit")).to_be_enabled()
            assert p.evaluate("async()=>{const jobs=await api('/pilot/jobs');return jobs.import?.state==='cancelled'&&!jobs.export}"),"cancel did not leave empty disposable project"
            p.locator("#projects").select_option(selected);p.locator("#open").click()
            expect(p.locator("#status")).to_contain_text("Reopened")
            expect(p.locator("#first")).to_have_value("3");expect(p.locator("#last")).to_have_value("9")
            expect(p.locator("#download")).to_be_hidden()
            assert p.evaluate("async path=>{const r=await localRequest(path);return r.status===404}",old_ticket),"retired download ticket revived"
            with open(config["native_output"],"rb") as rendered:assert hashlib.file_digest(rendered,"sha256").hexdigest()==saved,"already downloaded copy changed"
        else:
            expect(p.locator("#render")).to_be_disabled() # protected Windows adapter not simulated
            download_contract(p,ctx,config["origin"])
        p.set_viewport_size({"width":390,"height":800})
        assert p.evaluate("document.documentElement.scrollWidth<=innerWidth")
        p.locator("#quit").click();expect(p.locator("#status")).to_contain_text("has closed")
        assert p.evaluate("sessionStorage.getItem('cut.trim.session.v1')===null"),"quit retained session capability"
        assert not errors and not blocked, (errors,blocked)
        ctx.close();browser.close()
    print("Chromium: authenticated open, create, explicit MP4 selection, real 12-frame import, invalid range refusal, exact [3,9) save/reopen, narrow viewport, quit; zero script errors or external requests.")
    return selected
if __name__=="__main__":run(json.load(sys.stdin))
