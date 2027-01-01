"use strict";
const $=id=>document.getElementById(id);
const profile="cut.windows.protected.paired-av.1",sessionKey="cut.linked.session.v1",sessionShape=/^[A-Za-z0-9_-]{43}$/;
let state={},busy=false,pending=null,locked=false,closing=false,verified=null,liveBlob=null;
function obtainSession(){const f=location.hash;if(f)history.replaceState(null,"",location.pathname);try{if(f.startsWith("#cut-session=")&&sessionShape.test(f.slice(13)))sessionStorage.setItem(sessionKey,f.slice(13));const s=sessionStorage.getItem(sessionKey);return sessionShape.test(s||"")?s:""}catch{return""}}
let session=obtainSession();
function clearSession(){session="";try{sessionStorage.removeItem(sessionKey)}catch{}}
const msg=t=>{$("status").textContent=t;};const scope=()=>({workspaceId:state.workspaceId||"",revisionId:state.revisionId||""});
async function localRequest(path,options={}){
 if(!session||typeof path!=="string"||!path.startsWith("/")||path.startsWith("//")||new URL(path,location.origin).origin!==location.origin)throw Error("Open CUT Linked Edit Room from its private local entry.");
 const headers=new Headers(options.headers);headers.set("X-CUT-Trim-Session",session);
 const response=await fetch(path,{...options,headers,mode:"same-origin",credentials:"omit",cache:"no-store",redirect:"error",referrerPolicy:"no-referrer"});
 if(response.status===401){clearSession();buttons();throw Error("Linked Edit Room session ended. Reopen it from CUT.")}
 return response
}
async function api(path,body,extra){const o=extra||{method:body===undefined?"GET":"POST",headers:body===undefined?{}:{"Content-Type":"application/json"},body:body===undefined?undefined:JSON.stringify(body)};const r=await localRequest(path,o);const v=await r.json();if(!r.ok)throw Error(v.error||"Request refused.");return v}
function paired(s){return Number.isInteger(s.frames)&&s.frames>0&&s.frames<=120&&s.sampleRate===48000&&s.channels===2&&s.sourceSamples===s.frames*1600}
function range(){const a=$("first").valueAsNumber,b=$("last").valueAsNumber;return paired(state)&&Number.isInteger(a)&&Number.isInteger(b)&&a>=0&&a<b&&b<=state.frames?[a,b]:null}
function savedDraft(){const r=range();return !!r&&!!state.saved&&r[0]===state.in&&r[1]===state.end&&state.samples===(r[1]-r[0])*1600}
function discardDownload(){verified=null;$("download").hidden=true}
function buttons(){
 const r=range(),idle=!!session&&!locked&&!busy&&!closing;
 for(const id of ["video-range","audio-range"]){const el=$(id);el.hidden=!r;if(r){el.style.left=(100*r[0]/state.frames)+"%";el.style.width=(100*(r[1]-r[0])/state.frames)+"%"}}
 $("create").disabled=!idle;$("open").disabled=!idle||!$("projects").value;
 $("file").disabled=!idle||!state.workspaceId||state.frames>0;
 $("first").disabled=$("last").disabled=!idle||!paired(state);
 $("save").disabled=!idle||!r||savedDraft();
 $("render").disabled=!idle||!state.canExport||!savedDraft();
 $("cancel").disabled=!session||!pending||!busy||closing;
 $("download").disabled=!idle||!verified||!savedDraft();$("quit").disabled=!idle;
 const n=r?r[1]-r[0]:0;$("duration").textContent=r?String(n):"—";$("seconds").textContent=r?(n/30).toFixed(3)+" s":"—";$("samples").textContent=r?(n*1600).toLocaleString("en-US"):"—";
 $("saved-state").textContent=savedDraft()?"Saved linked trim":state.saved?"Unsaved range":"Not saved";$("saved-state").dataset.saved=String(savedDraft());
 $("summary").textContent=state.saved?(savedDraft()?"Saved pair · picture and audio":"Unsaved range · save both tracks before export"):"Choose a verified linked original.";
 $("audio-status").textContent=paired(state)?"Verified stereo original · every kept frame retains its 1,600 corresponding sample pairs. Both tracks remain linked.":"Picture + stereo stay together. A verified paired original is required; no mute or discard option."
}
function show(s){state=s;$("choose").hidden=!!s.frames;$("current").textContent=s.title?"Open: "+s.title:"No project open.";$("source").textContent=paired(s)?s.source+" · "+s.frames+" frames · "+s.sourceSamples.toLocaleString("en-US")+" stereo pairs":"No verified paired source selected.";$("first").value=s.frames?s.in:"";$("last").value=s.frames?s.end:"";$("first").max=Math.max(0,s.frames-1);$("last").max=s.frames;$("frame-max").textContent=s.frames||"—";$("sample-max").textContent=s.frames?s.sourceSamples.toLocaleString("en-US"):"—";discardDownload();buttons()}
function receiptMatches(r){return !!r&&paired(state)&&state.saved&&/^\/high\/exports\/[A-Za-z0-9_-]{43}$/.test(r.downloadUrl)&&r.renderProfile===profile&&r.workspaceId===state.workspaceId&&r.revisionId===state.revisionId&&r.captionRevisionId===state.captionRevisionId&&/^[a-f0-9]{64}$/.test(r.captionTrackSha256)&&/^[a-f0-9]{64}$/.test(r.sha256)&&Number.isSafeInteger(r.bytes)&&r.bytes>0&&r.bytes<=4194304&&r.frames===state.end-state.in&&r.width===1280&&r.height===720&&r.audio===true&&Number.isSafeInteger(r.presentedSamples)&&r.presentedSamples===r.frames*1600&&r.presentedSamples===state.samples&&r.frameRate?.numerator===30&&r.frameRate?.denominator===1&&(!r.luts||(Array.isArray(r.luts)&&r.luts.length===0))}
function receipt(r){verified=receiptMatches(r)?r:null;$("download").hidden=!verified;buttons()}
async function verifiedDownload(){
 const proof=verified;if(!receiptMatches(proof)||!savedDraft())throw Error("Export the current saved linked trim first.");
 const response=await localRequest(proof.downloadUrl);
 if(!response.ok||response.status!==200||response.headers.get("Content-Type")!=="video/mp4"||response.headers.get("Content-Length")!==String(proof.bytes)||response.headers.get("X-CUT-Workspace")!==proof.workspaceId||response.headers.get("X-CUT-Revision")!==proof.revisionId||response.headers.get("X-CUT-Caption-Revision")!==proof.captionRevisionId||response.headers.get("X-CUT-Caption-SHA256")!==proof.captionTrackSha256||response.headers.get("X-CUT-Output-SHA256")!==proof.sha256||response.headers.get("X-CUT-Audio-Present")!=="true"||response.headers.get("X-CUT-Presented-Samples")!==String(proof.presentedSamples)){if(response.body)await response.body.cancel();throw Error("Paired output receipt or exact audio sample count changed. Export again.")}
 const reader=response.body.getReader(),bytes=new Uint8Array(proof.bytes);let offset=0;
 try{for(;;){const z=await reader.read();if(z.done)break;if(z.value.length>bytes.length-offset)throw Error("Output exceeds verified length.");bytes.set(z.value,offset);offset+=z.value.length}}
 finally{await reader.cancel().catch(()=>{});reader.releaseLock()}
 if(offset!==bytes.length)throw Error("Output length differs.");
 const hash=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",bytes)),x=>x.toString(16).padStart(2,"0")).join("");if(hash!==proof.sha256)throw Error("Output integrity check failed.");
 const current=await api("/pilot/state"),jobs=await api("/pilot/jobs");
 if(!savedDraft()||!receiptMatches(proof)||!paired(current)||!current.saved||current.workspaceId!==proof.workspaceId||current.revisionId!==proof.revisionId||current.captionRevisionId!==proof.captionRevisionId||current.in!==state.in||current.end!==state.end||current.samples!==proof.presentedSamples||!receiptMatches(jobs.export)||jobs.export.downloadUrl!==proof.downloadUrl||jobs.export.sha256!==proof.sha256||jobs.export.bytes!==proof.bytes||jobs.export.captionTrackSha256!==proof.captionTrackSha256||jobs.export.presentedSamples!==proof.presentedSamples)throw Error("Saved paired scope changed. Export the current result instead.");
 if(liveBlob)URL.revokeObjectURL(liveBlob);
 const link=document.createElement("a"),url=URL.createObjectURL(new Blob([bytes],{type:"video/mp4"}));liveBlob=url;
 try{link.href=url;link.download="cut-linked-edit.mp4";link.hidden=true;document.body.append(link);link.click()}
 finally{link.remove();setTimeout(()=>{if(liveBlob===url){URL.revokeObjectURL(url);liveBlob=null}},30000)}
 msg("Verified picture and stereo MP4 sent to your browser’s download destination.")
}
async function refresh(){
 const v=await api("/pilot/state");show(v);const p=await api("/pilot/projects"),sel=$("projects");sel.replaceChildren();
 for(const item of p.projects||[]){const op=document.createElement("option");op.value=item.workspaceId;op.textContent=item.title;sel.append(op)}if(v.workspaceId)sel.value=v.workspaceId;
 const j=await api("/pilot/jobs");receipt(j.export);const active=[["upload",j.import],["render",j.render]].find(([,k])=>k&&["uploading","verifying","rendering"].includes(k.state));
 if(active){const [kind,job]=active;pending={kind,id:job.requestId,scope:{workspaceId:job.workspaceId,revisionId:job.revisionId}};busy=true}else{pending=null;busy=false}buttons()
}
async function run(fn){if(locked||closing)return;locked=true;buttons();try{await fn()}catch(e){msg(e.message);try{await refresh()}catch{}}finally{locked=false;buttons()}}
async function watch(kind,id){for(let i=0;i<1800&&!closing;i++){const j=await api("/pilot/jobs"),v=kind==="upload"?j.import:j.render;if(!v||v.requestId!==id)throw Error("Job changed; reopen to review the saved scope.");if(!["uploading","verifying","rendering"].includes(v.state)){pending=null;busy=false;await refresh();if(v.state==="done"){msg(kind==="upload"?"Paired source and stereo clock verified. Choose one linked range.":"Picture and stereo verified. Save verified MP4 to keep your copy.");return}throw Error(v.error||("Job "+v.state+". Your original remains untouched."))}msg(kind==="upload"?"Checking original picture and exact stereo presentation…":"Rendering and independently verifying picture and stereo alignment…");await new Promise(ok=>setTimeout(ok,500))}throw Error("Refresh to review the current saved job.")}
$("create").onclick=()=>run(async()=>{const title=$("name").value.trim();if(!title)throw Error("Give your project a name.");await api("/pilot/new",{...scope(),title});await refresh();msg("Project ready. Select one linked picture + stereo MP4.")});
$("open").onclick=()=>run(async()=>{await api("/pilot/open",{...scope(),targetWorkspaceId:$("projects").value});await refresh();msg("Reopened saved linked project.")});$("projects").onchange=buttons;
$("file").onchange=()=>run(async()=>{const f=$("file").files[0];$("file").value="";if(!f)return;if(f.size<1||f.size>4194304||!f.name.toLowerCase().endsWith(".mp4"))throw Error("Choose a paired MP4 no larger than 4 MiB.");const s=scope(),id=crypto.randomUUID(),r=await api("/pilot/source",{...s,requestId:id,kind:"paired-av",label:f.name,bytes:f.size});pending={kind:"upload",id,scope:s};busy=true;buttons();try{await api("/pilot/chunk/"+r.id,undefined,{method:"POST",headers:{"Content-Type":"application/octet-stream","X-CUT-Offset":"0"},body:f});await api("/pilot/upload",{...s,requestId:id})}catch(e){try{await api("/pilot/cancel-upload",{...s,requestId:id})}catch{}throw e}await watch("upload",id)});
$("first").oninput=$("last").oninput=()=>{discardDownload();buttons()};
$("save").onclick=()=>run(async()=>{const r=range();if(!r)throw Error("Choose an exact linked range.");await api("/pilot/save",{...scope(),captionRevisionId:state.captionRevisionId,in:r[0],end:r[1]});await refresh();msg("Both clips and duration saved in one linked revision.")});
$("render").onclick=()=>run(async()=>{if(!savedDraft())throw Error("Save the current linked range first.");const id=crypto.randomUUID(),s=scope();await api("/pilot/render",{...s,requestId:id,captionRevisionId:state.captionRevisionId});pending={kind:"render",id,scope:s};busy=true;buttons();await watch("render",id)});
$("cancel").onclick=async()=>{if(!pending)return;const j=pending;try{await api(j.kind==="render"?"/pilot/cancel-render":"/pilot/cancel-upload",{...j.scope,requestId:j.id});msg("Cancellation requested. Reviewing saved state.");if(!locked)await refresh()}catch(e){msg(e.message)}};
$("download").onclick=()=>run(verifiedDownload);
$("quit").onclick=()=>run(async()=>{await api("/pilot/quit",scope());clearSession();discardDownload();closing=true;msg("CUT Linked Edit Room is closed. You can close this window.");buttons()});
buttons();if(!session)msg("Open CUT Linked Edit Room from its private local entry.");else run(async()=>{await refresh();if(pending){if(pending.kind==="upload"){msg("An upload is unfinished. Cancel it before choosing another source.");return}await watch(pending.kind,pending.id)}else msg(state.workspaceId?"Your saved linked project is open.":"Create or open a saved linked project.")});
