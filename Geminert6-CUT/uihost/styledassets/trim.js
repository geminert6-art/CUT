"use strict";
const $=id=>document.getElementById(id);
const profile="cut.windows.protected.paired-styled-lut.1",sessionKey="cut.styledlinked.session.v1",sessionShape=/^[A-Za-z0-9_-]{43}$/;
let state={},busy=false,pending=null,locked=false,closing=false,verified=null,liveBlob=null,original=null,review=null,reviewEpoch=0,openEpoch=0,pageActive=true;
function obtainSession(){const f=location.hash;if(f)history.replaceState(null,"",location.pathname);try{if(f.startsWith("#cut-session=")&&sessionShape.test(f.slice(13)))sessionStorage.setItem(sessionKey,f.slice(13));const s=sessionStorage.getItem(sessionKey);return sessionShape.test(s||"")?s:""}catch{return""}}
let session=obtainSession();
function clearSession(){session="";clearReviewScope();try{sessionStorage.removeItem(sessionKey)}catch{}}
const msg=t=>{$("status").textContent=t;};const scope=()=>({workspaceId:state.workspaceId||"",revisionId:state.revisionId||""});
async function localRequest(path,options={}){
 if(!session||typeof path!=="string"||!path.startsWith("/")||path.startsWith("//")||new URL(path,location.origin).origin!==location.origin)throw Error("Open CUT Styled Linked Room from its private local entry.");
 const headers=new Headers(options.headers);headers.set("X-CUT-Trim-Session",session);
 const response=await fetch(path,{...options,headers,mode:"same-origin",credentials:"omit",cache:"no-store",redirect:"error",referrerPolicy:"no-referrer"});
 if(response.status===401){clearSession();buttons();throw Error("Styled Linked Room session ended. Reopen it from CUT.")}
 return response
}
async function api(path,body,extra){const o=extra||{method:body===undefined?"GET":"POST",headers:body===undefined?{}:{"Content-Type":"application/json"},body:body===undefined?undefined:JSON.stringify(body)};const r=await localRequest(path,o);const v=await r.json();if(!r.ok)throw Error(v.error||"Request refused.");return v}
function paired(s){return Number.isInteger(s.frames)&&s.frames>0&&s.frames<=120&&s.sampleRate===48000&&s.channels===2&&s.sourceSamples===s.frames*1600}
function range(){const a=$("first").valueAsNumber,b=$("last").valueAsNumber;return paired(state)&&Number.isInteger(a)&&Number.isInteger(b)&&a>=0&&a<b&&b<=state.frames?[a,b]:null}
const validDigest=x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x);
function grade(){const n=$("intensity").valueAsNumber;return state.lut&&state.lut.format==="cube"&&validDigest(state.lut.sourceSha256)&&validDigest(state.lut.transformSha256)&&Number.isInteger(n)&&n>=1&&n<=1000?n:null}
function savedDraft(){const r=range();return !!r&&!!state.saved&&r[0]===state.in&&r[1]===state.end&&state.samples===(r[1]-r[0])*1600&&grade()!==null&&grade()===state.intensity}
function cueDraft(){const c={text:$("cue-text").value,first:$("cue-first").valueAsNumber,end:$("cue-end").valueAsNumber,size:$("cue-size").valueAsNumber,position:$("cue-position").value,color:$("cue-color").value};return c.text.trim()&&Number.isInteger(c.first)&&Number.isInteger(c.end)&&c.first>=0&&c.end>c.first&&c.end<=state.end-state.in&&Number.isInteger(c.size)&&c.size>=350&&c.size<=800?c:null}
function captionMatches(){const c=state.cue;if(!c?.id)return !$("cue-text").value.trim();const v=cueDraft();return !!v&&Object.keys(v).every(k=>v[k]===c[k])}
function allSaved(){return savedDraft()&&captionMatches()&&!!state.cue?.id}
function gradeProof(r,s=state){const l=r?.luts;return !!s.lut&&Array.isArray(l)&&l.length===1&&l[0].format==="cube"&&l[0].sourceSha256===s.lut.sourceSha256&&l[0].transformSha256===s.lut.transformSha256&&l[0].intensityPermille===s.intensity}
function captionProof(r,s=state){const p=r?.styled,n=s.cue?.end-s.cue?.first;return !!p&&s.cue?.id&&r.captionTrackSha256===s.captionHash&&p.trackSha256===s.captionHash&&p.fontSha256==="57f73e11f51999432bf7ab22ce55b6f945d5eca1bf824404cfa9ec2e3718c84e"&&validDigest(p.referenceRgbaSha256)&&validDigest(p.decodedRgbaSha256)&&p.frames===r.frames&&p.activeFrames===n&&p.visibleFrames===n&&n>0&&p.strongChangedPixels>=32}
// Review data has no persistent URL or capability. Revoke on scope change;
// never give the media element a private HTTP endpoint or session header.
function reviewMessage(t){$("review-status").textContent=t}
function revokeDownloadBlob(){if(liveBlob){URL.revokeObjectURL(liveBlob);liveBlob=null}}
function closeReview(message){
 reviewEpoch++;const previous=review;review=null;const v=$("review-video");
 if(previous){v.pause();v.removeAttribute("src");v.load();URL.revokeObjectURL(previous.url)}
 v.hidden=true;$("review-placeholder").hidden=false;$("review-transport").hidden=true;$("review-play").disabled=true;$("review-play").textContent="Play";$("review-mute").disabled=true;$("review-mute").textContent="Mute review";$("review-mute").setAttribute("aria-pressed","false");v.muted=false;$("review-seek").disabled=true;$("review-seek").value="0";$("review-time").textContent="0.000 / — s";$("review-label").textContent="NO MEDIA OPEN";
 if(message)reviewMessage(message)
}
function clearReviewScope(message="Choose and verify a source or render your saved edit."){openEpoch++;original=null;closeReview(message);revokeDownloadBlob();verified=null;$("download").hidden=true}
function originalMatches(s=state){return !!original&&!!session&&!closing&&pageActive&&original.workspaceId===s.workspaceId&&original.label===s.source&&original.frames===s.frames&&original.sourceSamples===s.sourceSamples&&paired(s)}
function sameReviewScope(s){return s.workspaceId===state.workspaceId&&s.revisionId===state.revisionId&&s.captionRevisionId===state.captionRevisionId}
function discardDownload(){verified=null;$("download").hidden=true;revokeDownloadBlob();if(review)closeReview("Review closed; reopen the original or the current verified result.");else reviewEpoch++}
function updateReviewClock(){
 const v=$("review-video"),t=$("review-seek"),d=v.duration;
 if(!review||v.currentSrc!==review.url||!Number.isFinite(d)||d<=0){t.disabled=true;$("review-play").disabled=true;$("review-mute").disabled=true;return}
 t.max=String(d);t.value=String(Math.min(v.currentTime,d));t.disabled=false;$("review-play").disabled=false;$("review-play").textContent=v.paused?"Play":"Pause";$("review-mute").disabled=false;$("review-mute").textContent=v.muted?"Unmute review":"Mute review";$("review-mute").setAttribute("aria-pressed",String(v.muted));$("review-time").textContent=v.currentTime.toFixed(3)+" / "+d.toFixed(3)+" s";
}
function installReview(kind,blob,epoch){
 if(epoch!==reviewEpoch||!session||closing||!pageActive||blob.size<1||blob.size>4194304)throw Error("Review scope changed. Open the current media again.");
 const v=$("review-video"),url=URL.createObjectURL(blob);review={kind,url};
 $("review-label").textContent=kind==="original"?"ORIGINAL · SELECTED FILE":"VERIFIED OUTPUT · SAVED EDIT";$("review-placeholder").hidden=true;v.hidden=false;$("review-transport").hidden=false;
 reviewMessage(kind==="original"?"Original selected file. No edits are applied.":"Verified saved export, including color, caption and stereo. Press Play to review.");msg(kind==="original"?"Selected original opened for local review.":"Current verified output opened for local review.");v.muted=false;v.src=url;v.load();
}
async function reviewOriginal(){
 closeReview("Checking the selected original…");const epoch=reviewEpoch,selection=original;
 if(!originalMatches())throw Error("Original review is only available for a verified file selected in this open session.");
 const current=await api("/pilot/state");
 if(epoch!==reviewEpoch||original!==selection||!sameReviewScope(current)||!originalMatches(current))throw Error("Original review scope changed. Reopen the selected file in a new project.");
 installReview("original",selection.file,epoch)
}
async function reviewOutput(){closeReview("Reading and verifying the current exported bytes…");const {bytes,epoch}=await verifiedOutputBytes();installReview("output",new Blob([bytes],{type:"video/mp4"}),epoch)}
function reviewDecodeFailure(){if(review&&player.getAttribute("src")===review.url){const kind=review.kind;closeReview("This browser could not decode the "+(kind==="original"?"selected original":"verified export")+". Your source, saved edit and verified download are unchanged.");msg("Local media review could not be decoded in this browser. Export remains available if verified.")}}
const player=$("review-video");for(const event of ["loadedmetadata","timeupdate","play","pause","ended","seeked","volumechange"])player.addEventListener(event,updateReviewClock);player.addEventListener("error",()=>{if(player.error)reviewDecodeFailure()});
$("review-play").onclick=()=>{if(!review||!pageActive||!session||closing||player.currentSrc!==review.url)return;if(player.paused){const current=review;player.play().catch(()=>{if(review===current)reviewDecodeFailure()})}else player.pause()};
$("review-mute").onclick=()=>{if(review&&pageActive&&session&&!closing&&player.currentSrc===review.url){player.muted=!player.muted;updateReviewClock()}};
$("review-seek").oninput=()=>{const seconds=$("review-seek").valueAsNumber;if(review&&player.currentSrc===review.url&&Number.isFinite(seconds)&&seconds>=0&&seconds<=player.duration)player.currentTime=seconds};
window.addEventListener("pagehide",()=>{pageActive=false;clearReviewScope()});window.addEventListener("pageshow",e=>{pageActive=true;if(e.persisted&&session&&!closing){buttons();run(refresh)}});
function buttons(){
 const r=range(),idle=!!session&&pageActive&&!locked&&!busy&&!closing;
 for(const id of ["video-range","audio-range"]){const el=$(id);el.hidden=!r;if(r){el.style.left=(100*r[0]/state.frames)+"%";el.style.width=(100*(r[1]-r[0])/state.frames)+"%"}}
 $("create").disabled=!idle;$("open").disabled=!idle||!$("projects").value;
 $("file").disabled=!idle||!state.workspaceId||state.frames>0;
 $("first").disabled=$("last").disabled=!idle||!paired(state);
 $("lut").disabled=!idle||!state.workspaceId||!!state.lut;$("intensity").disabled=!idle||!state.lut||!paired(state);$("pct").textContent=grade()===null?"—":(grade()/10).toFixed(1)+"%";
 $("save").disabled=!idle||!r||grade()===null||savedDraft()||(state.saved&&!captionMatches());$("reset").disabled=!idle||(savedDraft()&&captionMatches());
 const editable=idle&&savedDraft();for(const id of ["cue-text","cue-first","cue-end","cue-size","cue-position","cue-color"])$(id).disabled=!editable;
 $("save-caption").disabled=!editable||!cueDraft()||captionMatches();$("clear-caption").disabled=!editable||!state.cue?.id;
 $("caption-state").textContent=state.cue?.id?(captionMatches()?"Saved caption":"Unsaved caption"):"No saved caption";$("caption-state").dataset.saved=String(!!state.cue?.id&&captionMatches());$("cue-size-pct").textContent=($("cue-size").valueAsNumber/100).toFixed(2)+"%";$("cue-pos-guide").dataset.pos=$("cue-position").value;$("cue-pos-guide").dataset.color=$("cue-color").value;
 $("render").disabled=!idle||!state.canExport||!allSaved();
 $("cancel").disabled=!session||!pending||!busy||closing;
 $("download").disabled=!idle||!verified||!allSaved();$("quit").disabled=!idle;
 $("review-original").disabled=!idle||!originalMatches();$("review-output").disabled=!idle||!verified||!allSaved();$("original-status").textContent=originalMatches()?"Original is available in this open session. No edit or effect applied.":paired(state)?"Original review unavailable after reopening; the saved source remains intact. Render to review the verified edit.":"Original review requires a source selected and verified in this open session.";
 const n=r?r[1]-r[0]:0;$("duration").textContent=r?String(n):"—";$("seconds").textContent=r?(n/30).toFixed(3)+" s":"—";$("samples").textContent=r?(n*1600).toLocaleString("en-US"):"—";
 $("saved-state").textContent=savedDraft()?"Saved range + grade":state.saved?"Unsaved range or grade":"Not saved";$("saved-state").dataset.saved=String(savedDraft());
 $("summary").textContent=state.saved?(savedDraft()?(allSaved()?"Saved pair · grade + caption + stereo":"Save a visible caption before export"):"Unsaved range or grade · save before captions/export"):"Choose a verified linked original.";
 $("audio-status").textContent=paired(state)?"Verified stereo original · every kept frame retains its 1,600 corresponding sample pairs. Both tracks remain linked.":"Picture + stereo stay together. A verified paired original is required; no mute or discard option."
}
function show(s){if(original&&!originalMatches(s)){original=null;if(review?.kind==="original")closeReview("Original review scope cleared.");}state=s;$("choose").hidden=!!s.frames;$("current").textContent=s.title?"Open: "+s.title:"No project open.";$("source").textContent=paired(s)?s.source+" · "+s.frames+" frames · "+s.sourceSamples.toLocaleString("en-US")+" stereo pairs":"No verified paired source selected.";$("first").value=s.frames?s.in:"";$("last").value=s.frames?s.end:"";$("first").max=Math.max(0,s.frames-1);$("last").max=s.frames;$("frame-max").textContent=s.frames||"—";$("sample-max").textContent=s.frames?s.sourceSamples.toLocaleString("en-US"):"—";$("choose-lut").hidden=!!s.lut;$("lut-state").textContent=s.lut?"Verified immutable .cube · "+s.lut.sourceSha256.slice(0,12)+"…":"No selected grade.";$("intensity").value=s.intensity||1000;const c=s.cue||{};$("cue-text").value=c.text||"";$("cue-first").value=c.first||0;$("cue-end").max=s.saved?s.end-s.in:0;$("cue-end").value=c.id?c.end:s.saved?s.end-s.in:"";$("cue-size").value=c.size||550;$("cue-position").value=c.position||"bottom";$("cue-color").value=c.color||"white";discardDownload();buttons()}
function receiptMatches(r){return !!r&&paired(state)&&state.saved&&/^\/high\/exports\/[A-Za-z0-9_-]{43}$/.test(r.downloadUrl)&&r.renderProfile===profile&&r.workspaceId===state.workspaceId&&r.revisionId===state.revisionId&&r.captionRevisionId===state.captionRevisionId&&/^[a-f0-9]{64}$/.test(r.captionTrackSha256)&&/^[a-f0-9]{64}$/.test(r.sha256)&&Number.isSafeInteger(r.bytes)&&r.bytes>0&&r.bytes<=4194304&&r.frames===state.end-state.in&&r.width===1280&&r.height===720&&r.audio===true&&Number.isSafeInteger(r.presentedSamples)&&r.presentedSamples===r.frames*1600&&r.presentedSamples===state.samples&&r.frameRate?.numerator===30&&r.frameRate?.denominator===1&&gradeProof(r)&&captionProof(r)}
function receipt(r){const next=receiptMatches(r)?r:null;if(review?.kind==="output"&&(!next||!verified||next.downloadUrl!==verified.downloadUrl||next.sha256!==verified.sha256))closeReview("Verified output receipt changed. Review the current result instead.");verified=next;$("download").hidden=!verified;buttons()}
async function verifiedOutputBytes(){
 const proof=verified,epoch=reviewEpoch;if(!receiptMatches(proof)||!allSaved())throw Error("Export the current saved linked trim first.");
 const response=await localRequest(proof.downloadUrl);
 if(!response.ok||response.status!==200||response.headers.get("Content-Type")!=="video/mp4"||response.headers.get("Content-Length")!==String(proof.bytes)||response.headers.get("X-CUT-Workspace")!==proof.workspaceId||response.headers.get("X-CUT-Revision")!==proof.revisionId||response.headers.get("X-CUT-Caption-Revision")!==proof.captionRevisionId||response.headers.get("X-CUT-Caption-SHA256")!==proof.captionTrackSha256||response.headers.get("X-CUT-Output-SHA256")!==proof.sha256||response.headers.get("X-CUT-Audio-Present")!=="true"||response.headers.get("X-CUT-Presented-Samples")!==String(proof.presentedSamples)||response.headers.get("X-CUT-LUT-Source-SHA256")!==proof.luts[0].sourceSha256||response.headers.get("X-CUT-LUT-Transform-SHA256")!==proof.luts[0].transformSha256||response.headers.get("X-CUT-LUT-Intensity")!==String(proof.luts[0].intensityPermille)||response.headers.get("X-CUT-Caption-Visible-Frames")!==String(proof.styled.visibleFrames)){if(response.body)await response.body.cancel();throw Error("Paired output receipt or exact audio sample count changed. Export again.")}
 const reader=response.body.getReader(),bytes=new Uint8Array(proof.bytes);let offset=0;
 try{for(;;){const z=await reader.read();if(z.done)break;if(z.value.length>bytes.length-offset)throw Error("Output exceeds verified length.");bytes.set(z.value,offset);offset+=z.value.length}}
 finally{await reader.cancel().catch(()=>{});reader.releaseLock()}
 if(offset!==bytes.length)throw Error("Output length differs.");
 const hash=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",bytes)),x=>x.toString(16).padStart(2,"0")).join("");if(hash!==proof.sha256)throw Error("Output integrity check failed.");
 const current=await api("/pilot/state"),jobs=await api("/pilot/jobs");
 if(epoch!==reviewEpoch||!session||closing||!pageActive||verified!==proof||!allSaved()||!receiptMatches(proof)||!paired(current)||!current.saved||current.workspaceId!==proof.workspaceId||current.revisionId!==proof.revisionId||current.captionRevisionId!==proof.captionRevisionId||current.in!==state.in||current.end!==state.end||current.samples!==proof.presentedSamples||!gradeProof(proof,current)||!captionProof(proof,current)||!receiptMatches(jobs.export)||jobs.export.downloadUrl!==proof.downloadUrl||jobs.export.sha256!==proof.sha256||jobs.export.bytes!==proof.bytes||jobs.export.captionTrackSha256!==proof.captionTrackSha256||jobs.export.presentedSamples!==proof.presentedSamples)throw Error("Saved paired scope changed. Export the current result instead.");
 return {bytes,epoch}
}
async function verifiedDownload(){
 const {bytes,epoch}=await verifiedOutputBytes();if(epoch!==reviewEpoch||!session||closing||!pageActive)throw Error("Output scope changed. Export again.");revokeDownloadBlob();
 const link=document.createElement("a"),url=URL.createObjectURL(new Blob([bytes],{type:"video/mp4"}));liveBlob=url;
 try{link.href=url;link.download="cut-styled-linked.mp4";link.hidden=true;document.body.append(link);link.click()}
 finally{link.remove();setTimeout(()=>{if(liveBlob===url){URL.revokeObjectURL(url);liveBlob=null}},30000)}
 msg("Verified grade, visible caption and stereo MP4 sent to your browser’s download destination.")
}
async function refresh(){
 const v=await api("/pilot/state");show(v);const p=await api("/pilot/projects"),sel=$("projects");sel.replaceChildren();
 for(const item of p.projects||[]){const op=document.createElement("option");op.value=item.workspaceId;op.textContent=item.title;sel.append(op)}if(v.workspaceId)sel.value=v.workspaceId;
 const j=await api("/pilot/jobs");receipt(j.export);const active=[["upload",j.import],["render",j.render]].find(([,k])=>k&&["uploading","verifying","rendering"].includes(k.state));
 if(active){const [kind,job]=active;pending={kind,id:job.requestId,scope:{workspaceId:job.workspaceId,revisionId:job.revisionId}};busy=true}else{pending=null;busy=false}buttons()
}
async function run(fn){if(locked||closing||!pageActive)return;locked=true;buttons();try{await fn()}catch(e){msg(e.message);try{await refresh()}catch{}}finally{locked=false;buttons()}}
async function watch(kind,id){for(let i=0;i<1800&&!closing;i++){const j=await api("/pilot/jobs"),v=kind==="upload"?j.import:j.render;if(!v||v.requestId!==id)throw Error("Job changed; reopen to review the saved scope.");if(!["uploading","verifying","rendering"].includes(v.state)){pending=null;busy=false;await refresh();if(v.state==="done"){msg(kind==="upload"?"Paired source and stereo clock verified. Choose one linked range.":"Color, visible caption and stereo verified. Review or save verified MP4.");return v}throw Error(v.error||("Job "+v.state+". Your original remains untouched."))}msg(kind==="upload"?"Checking original picture and exact stereo presentation…":"Rendering and independently verifying picture and stereo alignment…");await new Promise(ok=>setTimeout(ok,500))}throw Error("Refresh to review the current saved job.")}
$("create").onclick=()=>run(async()=>{const title=$("name").value.trim();if(!title)throw Error("Give your project a name.");clearReviewScope();await api("/pilot/new",{...scope(),title});await refresh();msg("Project ready. Select one linked picture + stereo MP4.")});
$("open").onclick=()=>run(async()=>{clearReviewScope();await api("/pilot/open",{...scope(),targetWorkspaceId:$("projects").value});await refresh();msg("Reopened saved linked project.")});$("projects").onchange=buttons;
$("file").onchange=()=>run(async()=>{const f=$("file").files[0];$("file").value="";if(!f)return;if(f.size<1||f.size>4194304||!f.name.toLowerCase().endsWith(".mp4"))throw Error("Choose a paired MP4 no larger than 4 MiB.");// Freeze the explicitly selected bytes once so upload and local review
 // use the same bounded immutable Blob even if its backing file later changes.
 const s=scope(),id=crypto.randomUUID(),epoch=openEpoch,raw=await f.arrayBuffer();if(raw.byteLength!==f.size||epoch!==openEpoch||!pageActive||!session||closing||s.workspaceId!==state.workspaceId||s.revisionId!==state.revisionId)throw Error("Selected file or project changed before upload.");const selected=new Blob([raw],{type:"video/mp4"}),r=await api("/pilot/source",{...s,requestId:id,kind:"paired-av",label:f.name,bytes:selected.size});pending={kind:"upload",id,scope:s};busy=true;buttons();try{await api("/pilot/chunk/"+r.id,undefined,{method:"POST",headers:{"Content-Type":"application/octet-stream","X-CUT-Offset":"0"},body:selected});await api("/pilot/upload",{...s,requestId:id})}catch(e){try{await api("/pilot/cancel-upload",{...s,requestId:id})}catch{}throw e}const accepted=await watch("upload",id);if(session&&!closing&&pageActive&&epoch===openEpoch&&accepted?.requestId===id&&accepted.id===r.id&&accepted.state==="done"&&accepted.workspaceId===s.workspaceId&&accepted.revisionId===s.revisionId&&accepted.acceptedRevision===state.revisionId&&accepted.kind==="paired-av"&&accepted.total===selected.size&&accepted.received===selected.size&&accepted.label===state.source&&state.workspaceId===s.workspaceId&&paired(state)){original={file:selected,workspaceId:s.workspaceId,label:accepted.label,frames:state.frames,sourceSamples:state.sourceSamples};reviewMessage("Selected original verified. Press Review original to see and hear the source.");buttons()}});
$("lut").onchange=()=>run(async()=>{const f=$("lut").files[0];$("lut").value="";if(!f)return;if(f.size<1||f.size>65536||!f.name.toLowerCase().endsWith(".cube"))throw Error("Choose one supported 1D .cube up to 64 KiB.");await api("/pilot/lut",undefined,{method:"POST",headers:{"Content-Type":"application/octet-stream","X-CUT-LUT-Format":"cube","X-CUT-LUT-Bits":"0","X-CUT-Workspace":scope().workspaceId,"X-CUT-Revision":scope().revisionId},body:f});await refresh();msg("Verified one immutable color look. Save the linked range and grade.")});
for(const id of ["first","last","intensity","cue-text","cue-first","cue-end","cue-size","cue-position","cue-color"])$(id).oninput=()=>{discardDownload();buttons()};
$("reset").onclick=()=>run(refresh);
$("save-caption").onclick=()=>run(async()=>{const c=cueDraft();if(!c||!savedDraft())throw Error("Save range and grade then choose a valid caption.");await api("/pilot/caption",{...scope(),captionRevisionId:state.captionRevisionId,op:"save",...c});await refresh();msg("Visible caption saved in its own exact revision.")});
$("clear-caption").onclick=()=>run(async()=>{if(!savedDraft())throw Error("Discard unsaved range changes first.");await api("/pilot/caption",{...scope(),captionRevisionId:state.captionRevisionId,op:"clear"});await refresh();msg("Caption cleared explicitly. Save a new cue before export.")});
$("save").onclick=()=>run(async()=>{const r=range();if(!r||grade()===null)throw Error("Choose an exact linked range and verified LUT intensity.");await api("/pilot/save",{...scope(),captionRevisionId:state.captionRevisionId,in:r[0],end:r[1],intensity:grade(),lutSourceSHA256:state.lut.sourceSha256,lutTransformSHA256:state.lut.transformSha256});await refresh();msg("Both clips, duration and grade saved in one linked revision.")});
$("render").onclick=()=>run(async()=>{if(!allSaved())throw Error("Save linked range, grade and caption first.");closeReview("Rendering current saved edit; review will be available after verification.");discardDownload();const id=crypto.randomUUID(),s=scope();await api("/pilot/render",{...s,requestId:id,captionRevisionId:state.captionRevisionId});pending={kind:"render",id,scope:s};busy=true;buttons();await watch("render",id)});
$("cancel").onclick=async()=>{if(!pending)return;closeReview("Review closed during cancellation.");discardDownload();const j=pending;try{await api(j.kind==="render"?"/pilot/cancel-render":"/pilot/cancel-upload",{...j.scope,requestId:j.id});msg("Cancellation requested. Reviewing saved state.");if(!locked)await refresh()}catch(e){msg(e.message)}};
$("review-original").onclick=()=>run(reviewOriginal);$("review-output").onclick=()=>run(reviewOutput);
$("download").onclick=()=>run(verifiedDownload);
$("quit").onclick=()=>run(async()=>{clearReviewScope("Review closed.");await api("/pilot/quit",scope());clearSession();closing=true;msg("CUT Styled Linked Room is closed. You can close this window.");buttons()});
buttons();if(!session)msg("Open CUT Styled Linked Room from its private local entry.");else run(async()=>{await refresh();if(pending){if(pending.kind==="upload"){msg("An upload is unfinished. Cancel it before choosing another source.");return}await watch(pending.kind,pending.id)}else msg(state.workspaceId?"Your saved linked project is open.":"Create or open a saved linked project.")});
