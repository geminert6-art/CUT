"use strict";
const $=id=>document.getElementById(id); let state={},busy=false,pending=null,locked=false,closing=false,verified=null,liveBlob=null;
const sessionKey="cut.trim.session.v1",sessionShape=/^[A-Za-z0-9_-]{43}$/;
function obtainSession(){
  const fragment=location.hash;
  if(fragment)history.replaceState(null,"",location.pathname);
  try{
    if(fragment.startsWith("#cut-session=")&&sessionShape.test(fragment.slice(13)))sessionStorage.setItem(sessionKey,fragment.slice(13));
    const saved=sessionStorage.getItem(sessionKey);
    return sessionShape.test(saved||"")?saved:"";
  }catch{return ""}
}
let session=obtainSession();
function clearSession(){session="";try{sessionStorage.removeItem(sessionKey)}catch{}}
async function localRequest(path,options={}){
  // Only the exact current origin, never a protocol-relative or absolute URL.
  if(!session||typeof path!=="string"||!path.startsWith("/")||path.startsWith("//")||new URL(path,location.origin).origin!==location.origin)throw Error("Open CUT from its local launcher.");
  const headers=new Headers(options.headers);headers.set("X-CUT-Trim-Session",session);
  const response=await fetch(path,{...options,headers,mode:"same-origin",credentials:"omit",cache:"no-store",redirect:"error",referrerPolicy:"no-referrer"});
  if(response.status===401){clearSession();buttons();throw Error("Trim session ended. Open CUT from its local launcher.")}
  return response;
}
const msg=t=>{$("status").textContent=t;};const scope=()=>({workspaceId:state.workspaceId||"",revisionId:state.revisionId||""});
async function api(path,body,extra){const o=extra||{method:body===undefined?"GET":"POST",headers:body===undefined?{}:{"Content-Type":"application/json"},body:body===undefined?undefined:JSON.stringify(body)};const r=await localRequest(path,o);const v=await r.json();if(!r.ok)throw Error(v.error||"Request refused.");return v}
function range(){const a=$("first").valueAsNumber,b=$("last").valueAsNumber;return Number.isInteger(a)&&Number.isInteger(b)&&a>=0&&a<b&&b<=state.frames?[a,b]:null}
function buttons(){const r=range(),sel=$("selection");sel.hidden=!r;if(r){sel.style.left=(100*r[0]/state.frames)+"%";sel.style.width=(100*(r[1]-r[0])/state.frames)+"%"}const idle=!!session&&!locked&&!busy&&!closing;$("create").disabled=!idle;$("open").disabled=!idle||!$("projects").value;$("file").disabled=!idle||!state.workspaceId||state.frames>0;$("first").disabled=$("last").disabled=!idle||!state.frames;$("save").disabled=!idle||!r;$("render").disabled=!idle||!state.canExport||!r||r[0]!==state.in||r[1]!==state.end;$("cancel").disabled=!session||!pending||!busy||closing;$("download").disabled=!idle||!verified;$("quit").disabled=!idle;$("duration").textContent=r?(r[1]-r[0])+" frames · "+((r[1]-r[0])/30).toFixed(2)+" s":"Choose a valid range";}
function show(v){state=v;$("choose").hidden=!!v.frames;$("current").textContent=v.title?"Open: "+v.title:"No project open.";$("source").textContent=v.frames?v.source+" · "+v.frames+" frames":"No source selected.";$("first").value=v.frames?v.in:"";$("last").value=v.frames?v.end:"";$("first").max=Math.max(0,v.frames-1);$("last").max=v.frames;verified=null;$("download").hidden=true;buttons()}
function receiptMatches(r){
  return !!r&&/^\/high\/exports\/[A-Za-z0-9_-]{43}$/.test(r.downloadUrl)&&r.workspaceId===state.workspaceId&&r.revisionId===state.revisionId&&r.captionRevisionId===state.captionRevisionId&&/^[a-f0-9]{64}$/.test(r.captionTrackSha256)&&/^[a-f0-9]{64}$/.test(r.sha256)&&Number.isSafeInteger(r.bytes)&&r.bytes>0&&r.bytes<=4194304&&r.frames===state.end-state.in&&r.width===1280&&r.height===720&&r.audio===false&&r.frameRate?.numerator===30&&r.frameRate?.denominator===1;
}
function receipt(r){verified=receiptMatches(r)?r:null;$("download").hidden=!verified;buttons()}
async function verifiedDownload(){
  const proof=verified,selected=range();
  if(!receiptMatches(proof)||!selected||selected[0]!==state.in||selected[1]!==state.end)throw Error("Export the current saved trim first.");
  const response=await localRequest(proof.downloadUrl);
  if(!response.ok||response.status!==200||response.headers.get("Content-Type")!=="video/mp4"||response.headers.get("Content-Length")!==String(proof.bytes)||response.headers.get("X-CUT-Workspace")!==proof.workspaceId||response.headers.get("X-CUT-Revision")!==proof.revisionId||response.headers.get("X-CUT-Caption-Revision")!==proof.captionRevisionId||response.headers.get("X-CUT-Caption-SHA256")!==proof.captionTrackSha256||response.headers.get("X-CUT-Output-SHA256")!==proof.sha256){if(response.body)await response.body.cancel();throw Error("Output receipt changed. Export the saved trim again.")}
  const reader=response.body.getReader(),bytes=new Uint8Array(proof.bytes);
  let offset=0;
  try{for(;;){const result=await reader.read();if(result.done)break;if(result.value.length>bytes.length-offset)throw Error("Output exceeds its verified size.");bytes.set(result.value,offset);offset+=result.value.length}}
  finally{await reader.cancel().catch(()=>{});reader.releaseLock()}
  if(offset!==bytes.length)throw Error("Output did not match its verified size.");
  const hash=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",bytes)),x=>x.toString(16).padStart(2,"0")).join("");
  if(hash!==proof.sha256)throw Error("Output integrity check failed.");
  // A separate tab may have changed the current scope during the download.
  const current=await api("/pilot/state"),jobs=await api("/pilot/jobs");
  if(!receiptMatches(proof)||current.workspaceId!==proof.workspaceId||current.revisionId!==proof.revisionId||current.captionRevisionId!==proof.captionRevisionId||!receiptMatches(jobs.export)||jobs.export.downloadUrl!==proof.downloadUrl||jobs.export.sha256!==proof.sha256||jobs.export.bytes!==proof.bytes||jobs.export.captionTrackSha256!==proof.captionTrackSha256)throw Error("Export scope changed. Save the current result instead.");
  // Keep at most one small object URL. Never accumulate a new retained
  // browser-memory copy on every repeated click.
  if(liveBlob)URL.revokeObjectURL(liveBlob);
  const link=document.createElement("a"),url=URL.createObjectURL(new Blob([bytes],{type:"video/mp4"}));liveBlob=url;
  try{link.href=url;link.download="cut-trim.mp4";link.hidden=true;document.body.append(link);link.click()}
  finally{link.remove();setTimeout(()=>{if(liveBlob===url){URL.revokeObjectURL(url);liveBlob=null}},30000)}
  msg("Verified MP4 sent to your browser's download destination.");
}
async function refresh(){const v=await api("/pilot/state");show(v);const p=await api("/pilot/projects");const sel=$("projects");sel.replaceChildren();for(const item of p.projects||[]){const op=document.createElement("option");op.value=item.workspaceId;op.textContent=item.title;sel.append(op)}if(v.workspaceId)sel.value=v.workspaceId;const j=await api("/pilot/jobs");receipt(j.export);const active=[["upload",j.import],["render",j.render]].find(([,k])=>k&&["uploading","verifying","rendering"].includes(k.state));if(active){const [kind,job]=active;pending={kind,id:job.requestId,scope:{workspaceId:job.workspaceId,revisionId:job.revisionId}};busy=true} else {pending=null;busy=false}buttons()}
async function run(fn){if(locked||closing)return;locked=true;buttons();try{await fn()}catch(e){msg(e.message);try{await refresh()}catch{}}finally{locked=false;buttons()}}
async function watch(kind,id){for(let i=0;i<1800&&!closing;i++){const j=await api("/pilot/jobs");const v=kind==="upload"?j.import:j.render;if(!v||v.requestId!==id)throw Error("Job changed. Reopen the project to check it.");if(!["uploading","verifying","rendering"].includes(v.state)){pending=null;busy=false;await refresh();if(v.state==="done"){msg(kind==="upload"?"Source verified. Choose an in frame and exclusive end.":"Export verified. Use Save verified MP4 to keep your copy.");return}throw Error(v.error||("Job "+v.state+". The original was kept."))}msg(kind==="upload"?"Checking the selected file…":"Rendering and independently verifying your trim…");await new Promise(ok=>setTimeout(ok,500))}throw Error("The job is taking longer than expected. Refresh to check its saved status.")}
$("create").onclick=()=>run(async()=>{const title=$("name").value.trim();if(!title)throw Error("Give your project a name.");await api("/pilot/new",{...scope(),title});await refresh();msg("Project ready. Choose a silent MP4.")});
$("open").onclick=()=>run(async()=>{await api("/pilot/open",{...scope(),targetWorkspaceId:$("projects").value});await refresh();msg("Reopened saved project.")});$("projects").onchange=buttons;
$("file").onchange=()=>run(async()=>{const f=$("file").files[0];$("file").value="";if(!f)return;if(f.size<1||f.size>4194304)throw Error("Choose a file no larger than 4 MiB.");const s=scope(),id=crypto.randomUUID(),r=await api("/pilot/source",{...s,requestId:id,kind:"video",label:f.name,bytes:f.size});pending={kind:"upload",id,scope:s};busy=true;buttons();try{await api("/pilot/chunk/"+r.id,undefined,{method:"POST",headers:{"Content-Type":"application/octet-stream","X-CUT-Offset":"0"},body:f});await api("/pilot/upload",{...s,requestId:id})}catch(e){try{await api("/pilot/cancel-upload",{...s,requestId:id})}catch{}throw e}await watch("upload",id)});
$("first").oninput=$("last").oninput=()=>{verified=null;$("download").hidden=true;buttons()};
$("save").onclick=()=>run(async()=>{const r=range();if(!r)throw Error("Choose a valid range.");await api("/pilot/save",{...scope(),captionRevisionId:state.captionRevisionId,in:r[0],end:r[1]});await refresh();msg("Frame range saved.")});
$("render").onclick=()=>run(async()=>{const id=crypto.randomUUID(),s=scope();await api("/pilot/render",{...s,requestId:id,captionRevisionId:state.captionRevisionId});pending={kind:"render",id,scope:s};busy=true;buttons();await watch("render",id)});
$("cancel").onclick=async()=>{if(!pending)return;const j=pending;try{await api(j.kind==="render"?"/pilot/cancel-render":"/pilot/cancel-upload",{...j.scope,requestId:j.id});msg("Cancellation requested; checking saved state.");if(!locked)await refresh()}catch(e){msg(e.message)}};
$("download").onclick=()=>run(verifiedDownload);
$("quit").onclick=()=>run(async()=>{await api("/pilot/quit",scope());clearSession();verified=null;$("download").hidden=true;closing=true;msg("CUT Trim room has closed. You can close this window.");buttons()});
buttons();if(!session)msg("Open CUT from its local launcher.");else run(async()=>{await refresh();if(pending){if(pending.kind==="upload"){msg("An upload is unfinished. Cancel it before selecting a new source.");return}await watch(pending.kind,pending.id)}else msg(state.workspaceId?"Your saved trim is ready.":"Create or open a saved project.")});
