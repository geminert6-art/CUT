"use strict";
const $=id=>document.getElementById(id);
const keys=["intensity","left","right","top","bottom","x0","y0","x1","y1"];
const defaultLook={intensity:1000,left:0,right:0,top:0,bottom:0,x0:0,y0:0,x1:0,y1:0};
const profile="windows-native-protected-lut-motion-720p30-candidate",sessionKey="cut.effects.session.v1",sessionShape=/^[A-Za-z0-9_-]{43}$/;
let state={},busy=false,pending=null,locked=false,closing=false,verified=null,liveBlob=null;
function obtainSession(){const f=location.hash;if(f)history.replaceState(null,"",location.pathname);try{if(f.startsWith("#cut-session=")&&sessionShape.test(f.slice(13)))sessionStorage.setItem(sessionKey,f.slice(13));const s=sessionStorage.getItem(sessionKey);return sessionShape.test(s||"")?s:""}catch{return""}}
let session=obtainSession();
function clearSession(){session="";try{sessionStorage.removeItem(sessionKey)}catch{}}
const msg=t=>{$("status").textContent=t;};const scope=()=>({workspaceId:state.workspaceId||"",revisionId:state.revisionId||""});
async function localRequest(path,options={}){
  if(!session||typeof path!=="string"||!path.startsWith("/")||path.startsWith("//")||new URL(path,location.origin).origin!==location.origin)throw Error("Open CUT Effects Room from its private local entry.");
  const headers=new Headers(options.headers);headers.set("X-CUT-Trim-Session",session);
  const response=await fetch(path,{...options,headers,mode:"same-origin",credentials:"omit",cache:"no-store",redirect:"error",referrerPolicy:"no-referrer"});
  if(response.status===401){clearSession();buttons();throw Error("Effects session ended; reopen Effects Room.")}
  return response
}
async function api(path,body,extra){const opts=extra||{method:body===undefined?"GET":"POST",headers:body===undefined?{}:{"Content-Type":"application/json"},body:body===undefined?undefined:JSON.stringify(body)};const r=await localRequest(path,opts);const v=await r.json();if(!r.ok)throw Error(v.error||"Request refused.");return v}
function range(){const a=$("first").valueAsNumber,b=$("last").valueAsNumber;return Number.isInteger(a)&&Number.isInteger(b)&&a>=0&&a<b&&b<=state.frames?[a,b]:null}
function readLook(){
 const v={};for(const k of keys){const n=$(k).valueAsNumber*10,r=Math.round(n);if(!Number.isFinite(n)||Math.abs(n-r)>1e-6)return null;v[k]=r}
 if(v.intensity<1||v.intensity>1000||["left","right","top","bottom"].some(k=>v[k]<0||v[k]>999)||v.left+v.right>=1000||v.top+v.bottom>=1000||["x0","y0","x1","y1"].some(k=>v[k]<-1000||v[k]>1000))return null;
 const r=range();if(r&&r[1]-r[0]<2&&["x0","y0","x1","y1"].some(k=>v[k]!==0))return null;
 return v
}
function sameLook(a,b){return !!a&&!!b&&keys.every(k=>a[k]===b[k])}
function sameLUT(a,b,intensity){return !!a&&!!b&&a.sourceSha256===b.sourceSha256&&a.transformSha256===b.transformSha256&&a.format==="cube"&&b.format==="cube"&&(a.outputBits||0)===0&&(b.outputBits||0)===0&&a.intensityPermille===intensity}
function savedDraft(){const r=range();return !!r&&!!state.saved&&r[0]===state.in&&r[1]===state.end&&sameLook(readLook(),state.look)}
function discardDownload(){verified=null;$("download").hidden=true}
function drawGuide(v){for(const [id,x,y] of [["guide-a","x0","y0"],["guide-b","x1","y1"]]){const el=$(id);el.hidden=!v;if(v){el.style.transform="translate("+(v[x]/5)+"%, "+(v[y]/7)+"%)"}}}
function buttons(){
 const r=range(),v=readLook(),sel=$("selection"),idle=!!session&&!locked&&!busy&&!closing;
 sel.hidden=!r;if(r){sel.style.left=(100*r[0]/state.frames)+"%";sel.style.width=(100*(r[1]-r[0])/state.frames)+"%"}
 $("create").disabled=!idle;$("open").disabled=!idle||!$("projects").value;
 $("file").disabled=!idle||!state.workspaceId||state.frames>0;
 $("lut").disabled=!idle||!state.workspaceId||!!state.lut;
 $("first").disabled=$("last").disabled=!idle||!state.frames;
 for(const k of keys)$(k).disabled=!idle||!state.lut||!state.frames;
 $("intensity-slider").disabled=$("intensity").disabled;$("reset-motion").disabled=$("reset-crop").disabled=$("intensity").disabled;
 $("save").disabled=!idle||!r||!v||!state.lut||savedDraft();
 $("render").disabled=!idle||!state.canExport||!savedDraft();
 $("cancel").disabled=!session||!pending||!busy||closing;
 $("download").disabled=!idle||!verified||!savedDraft();$("quit").disabled=!idle;
 $("duration").textContent=r?(r[1]-r[0])+" frames · "+((r[1]-r[0])/30).toFixed(2)+" s":"Choose a valid range.";
 $("saved-state").textContent=savedDraft()?"Saved revision":state.saved?"Unsaved settings":"Not saved";
 $("saved-state").dataset.saved=String(savedDraft());$("summary").textContent=state.saved?(savedDraft()?"Saved effects · exact export scope":"Unsaved draft · save before export"):"Choose the original and its lookup table.";
 $("look-warning").textContent=!v&&state.lut&&state.frames?"Check percentages, opposing crop limits, and two-frame minimum for motion.":"";
 drawGuide(v)
}
function show(s){
 state=s;const v=s.look||defaultLook;$("choose").hidden=!!s.frames;$("choose-lut").hidden=!!s.lut;
 $("current").textContent=s.title?"Open: "+s.title:"No project open.";$("source").textContent=s.frames?s.source+" · "+s.frames+" frames":"No source selected.";
 $("lut-state").textContent=s.lut?"Verified 1D .cube · "+s.lut.sourceSha256.slice(0,12)+"…":"No lookup table selected.";
 $("first").value=s.frames?s.in:"";$("last").value=s.frames?s.end:"";$("first").max=Math.max(0,s.frames-1);$("last").max=s.frames;$("frame-max").textContent=s.frames||"—";
 for(const k of keys)$(k).value=v[k]/10;$("intensity-slider").value=$("intensity").value;
 discardDownload();buttons()
}
function receiptMatches(r){return !!r&&/^\/high\/exports\/[A-Za-z0-9_-]{43}$/.test(r.downloadUrl)&&r.renderProfile===profile&&r.workspaceId===state.workspaceId&&r.revisionId===state.revisionId&&r.captionRevisionId===state.captionRevisionId&&/^[a-f0-9]{64}$/.test(r.captionTrackSha256)&&/^[a-f0-9]{64}$/.test(r.sha256)&&Number.isSafeInteger(r.bytes)&&r.bytes>0&&r.bytes<=4194304&&r.frames===state.end-state.in&&r.width===1280&&r.height===720&&r.audio===false&&r.frameRate?.numerator===30&&r.frameRate?.denominator===1&&Array.isArray(r.luts)&&r.luts.length===1&&sameLUT(r.luts[0],state.lut,state.look?.intensity)}
function receipt(r){verified=receiptMatches(r)?r:null;$("download").hidden=!verified;buttons()}
async function verifiedDownload(){
 const proof=verified;if(!receiptMatches(proof)||!savedDraft())throw Error("Export the current saved effects revision first.");
 const response=await localRequest(proof.downloadUrl);
 if(!response.ok||response.status!==200||response.headers.get("Content-Type")!=="video/mp4"||response.headers.get("Content-Length")!==String(proof.bytes)||response.headers.get("X-CUT-Workspace")!==proof.workspaceId||response.headers.get("X-CUT-Revision")!==proof.revisionId||response.headers.get("X-CUT-Caption-Revision")!==proof.captionRevisionId||response.headers.get("X-CUT-Caption-SHA256")!==proof.captionTrackSha256||response.headers.get("X-CUT-Output-SHA256")!==proof.sha256){if(response.body)await response.body.cancel();throw Error("Output receipt changed; export the saved effects again.")}
 const reader=response.body.getReader(),bytes=new Uint8Array(proof.bytes);let offset=0;
 try{for(;;){const z=await reader.read();if(z.done)break;if(z.value.length>bytes.length-offset)throw Error("Output exceeds verified length.");bytes.set(z.value,offset);offset+=z.value.length}}
 finally{await reader.cancel().catch(()=>{});reader.releaseLock()}
 if(offset!==bytes.length)throw Error("Output length differs.");
 const hash=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",bytes)),x=>x.toString(16).padStart(2,"0")).join("");if(hash!==proof.sha256)throw Error("Output integrity check failed.");
 const current=await api("/pilot/state"),jobs=await api("/pilot/jobs");
 if(!savedDraft()||!receiptMatches(proof)||current.workspaceId!==proof.workspaceId||current.revisionId!==proof.revisionId||current.captionRevisionId!==proof.captionRevisionId||!sameLook(current.look,state.look)||!sameLUT(current.lut,state.lut,1000)||!receiptMatches(jobs.export)||jobs.export.downloadUrl!==proof.downloadUrl||jobs.export.sha256!==proof.sha256||jobs.export.bytes!==proof.bytes||jobs.export.captionTrackSha256!==proof.captionTrackSha256)throw Error("Export scope changed. Save the current result instead.");
 if(liveBlob)URL.revokeObjectURL(liveBlob);const link=document.createElement("a"),url=URL.createObjectURL(new Blob([bytes],{type:"video/mp4"}));liveBlob=url;
 try{link.href=url;link.download="cut-effects.mp4";link.hidden=true;document.body.append(link);link.click()}
 finally{link.remove();setTimeout(()=>{if(liveBlob===url){URL.revokeObjectURL(url);liveBlob=null}},30000)}
 msg("Verified MP4 sent to your browser’s download destination.");
}
async function refresh(){
 const v=await api("/pilot/state");show(v);const p=await api("/pilot/projects"),sel=$("projects");sel.replaceChildren();
 for(const item of p.projects||[]){const op=document.createElement("option");op.value=item.workspaceId;op.textContent=item.title;sel.append(op)}if(v.workspaceId)sel.value=v.workspaceId;
 const j=await api("/pilot/jobs");receipt(j.export);const active=[["upload",j.import],["render",j.render]].find(([,k])=>k&&["uploading","verifying","rendering"].includes(k.state));
 if(active){const [kind,job]=active;pending={kind,id:job.requestId,scope:{workspaceId:job.workspaceId,revisionId:job.revisionId}};busy=true}else{pending=null;busy=false}buttons()
}
async function run(fn){if(locked||closing)return;locked=true;buttons();try{await fn()}catch(e){msg(e.message);try{await refresh()}catch{}}finally{locked=false;buttons()}}
async function watch(kind,id){for(let i=0;i<1800&&!closing;i++){const j=await api("/pilot/jobs"),v=kind==="upload"?j.import:j.render;if(!v||v.requestId!==id)throw Error("Job changed; reopen to review saved state.");if(!["uploading","verifying","rendering"].includes(v.state)){pending=null;busy=false;await refresh();if(v.state==="done"){msg(kind==="upload"?"Original verified; choose your lookup table and effects.":"Export verified. Save verified MP4 to keep your copy.");return}throw Error(v.error||("Job "+v.state+". Your original is unchanged."))}msg(kind==="upload"?"Checking the selected original…":"Rendering and independently verifying every output frame…");await new Promise(ok=>setTimeout(ok,500))}throw Error("Refresh to review the current saved job.");}
$("create").onclick=()=>run(async()=>{const title=$("name").value.trim();if(!title)throw Error("Give your project a name.");await api("/pilot/new",{...scope(),title});await refresh();msg("Project ready. Choose a silent MP4 and a 1D .cube.")});
$("open").onclick=()=>run(async()=>{await api("/pilot/open",{...scope(),targetWorkspaceId:$("projects").value});await refresh();msg("Reopened saved effects project.")});$("projects").onchange=buttons;
$("file").onchange=()=>run(async()=>{const f=$("file").files[0];$("file").value="";if(!f)return;if(f.size<1||f.size>4194304)throw Error("Choose a file no larger than 4 MiB.");const s=scope(),id=crypto.randomUUID(),r=await api("/pilot/source",{...s,requestId:id,kind:"video",label:f.name,bytes:f.size});pending={kind:"upload",id,scope:s};busy=true;buttons();try{await api("/pilot/chunk/"+r.id,undefined,{method:"POST",headers:{"Content-Type":"application/octet-stream","X-CUT-Offset":"0"},body:f});await api("/pilot/upload",{...s,requestId:id})}catch(e){try{await api("/pilot/cancel-upload",{...s,requestId:id})}catch{}throw e}await watch("upload",id)});
$("lut").onchange=()=>run(async()=>{const f=$("lut").files[0];$("lut").value="";if(!f)return;if(f.size<1||f.size>65536||!f.name.toLowerCase().endsWith(".cube"))throw Error("Choose one 1D .cube file no larger than 64 KiB.");const s=scope();await api("/pilot/lut",undefined,{method:"POST",headers:{"Content-Type":"application/octet-stream","X-CUT-LUT-Format":"cube","X-CUT-LUT-Bits":"0","X-CUT-Workspace":s.workspaceId,"X-CUT-Revision":s.revisionId},body:f});await refresh();msg("Lookup table verified. Adjust its strength, crop and position.")});
function change(){discardDownload();buttons()}
$("first").oninput=$("last").oninput=change;
for(const k of keys)$(k).oninput=()=>{if(k==="intensity"&&$("intensity").validity.valid)$("intensity-slider").value=$("intensity").value;change()};
$("intensity-slider").oninput=()=>{$("intensity").value=$("intensity-slider").value;change()};
$("reset-crop").onclick=()=>{for(const k of ["left","right","top","bottom"])$(k).value=0;change()};$("reset-motion").onclick=()=>{for(const k of ["x0","y0","x1","y1"])$(k).value=0;change()};
$("save").onclick=()=>run(async()=>{const r=range(),look=readLook();if(!r||!look||!state.lut)throw Error("Select the lookup table and valid exact settings.");await api("/pilot/save",{...scope(),captionRevisionId:state.captionRevisionId,in:r[0],end:r[1],lutSourceSha256:state.lut.sourceSha256,lutTransformSha256:state.lut.transformSha256,look});await refresh();msg("Effects and exact frame range saved as one revision.")});
$("render").onclick=()=>run(async()=>{if(!savedDraft())throw Error("Save the current draft first.");const id=crypto.randomUUID(),s=scope();await api("/pilot/render",{...s,requestId:id,captionRevisionId:state.captionRevisionId});pending={kind:"render",id,scope:s};busy=true;buttons();await watch("render",id)});
$("cancel").onclick=async()=>{if(!pending)return;const j=pending;try{await api(j.kind==="render"?"/pilot/cancel-render":"/pilot/cancel-upload",{...j.scope,requestId:j.id});msg("Cancellation requested; reviewing saved scope.");if(!locked)await refresh()}catch(e){msg(e.message)}};
$("download").onclick=()=>run(verifiedDownload);
$("quit").onclick=()=>run(async()=>{await api("/pilot/quit",scope());clearSession();discardDownload();closing=true;msg("CUT Effects Room is closed. You can close this window.");buttons()});
buttons();if(!session)msg("Open CUT Effects Room from its private local entry.");else run(async()=>{await refresh();if(pending){if(pending.kind==="upload"){msg("An upload is unfinished; cancel it before choosing another source.");return}await watch(pending.kind,pending.id)}else msg(state.workspaceId?"Your saved project is open.":"Create or open a saved effects project.")});
