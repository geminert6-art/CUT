import { CaptionError, MAX_CUES, MAX_CUE_TEXT, byteLength, formatTime, parseTime,
  snapshot, sameTrack, applyOperation, activeIndex, suggestAt, sidecarFormat, srtTextPortable } from "./caption-model.mjs";

let uid=0;
const PAGE=24;
const element=(doc,tag,cls,content)=>{
  const node=doc.createElement(tag);
  if(cls)node.className=cls;
  if(content!=null)node.textContent=String(content);
  return node;
};
const errText=error=>error instanceof CaptionError?error.message:"The host could not complete this caption operation. Nothing was assumed saved.";

/**
 * Isolated caption lane. The host owns validated project/track revisions
 * and all persistence, seeking and actual sidecar import/export.
 */
export function mountCaptionLane(host,{getSnapshot,onChange,onSeek,onImport,onExport,onError=()=>{}}={}) {
  if(!host?.ownerDocument||typeof getSnapshot!=="function"||typeof onError!=="function")
    throw new TypeError("Caption lane requires a host and snapshot callback");
  const doc=host.ownerDocument, prefix="cut-caption-"+(++uid), signal=new AbortController();
  const node=(tag,cls,content)=>element(doc,tag,cls,content);
  const listen=(el,name,fn)=>el.addEventListener(name,fn,{signal:signal.signal});
  const button=(text,cls,fn)=>{
    const b=node("button","cut-cap-button"+(cls?" "+cls:""),text);
    b.type="button"; if(fn)listen(b,"click",fn);return b;
  };
  const region=node("section","cut-caption-lane");
  region.setAttribute("aria-labelledby",prefix+"-title");

  const head=node("header","cut-cap-header"), headText=node("div","cut-cap-headtext");
  const kicker=node("p","cut-cap-kicker","TEXT / CAPTION LANE");
  const title=node("h2","cut-cap-title","Captions");title.id=prefix+"-title";
  headText.append(kicker,title,node("p","cut-cap-lead","One precise, plain-text caption lane."));
  const badge=node("span","cut-cap-badge","PLAIN TEXT · 01");
  head.append(headText,badge);
  const toolbar=node("div","cut-cap-toolbar");
  const add=button("+ Add at playhead","cut-cap-primary",()=>beginAdd());
  const importButton=button("Import SRT / VTT","",()=>fileInput.click());
  const fileInput=node("input","cut-cap-file");fileInput.type="file";fileInput.accept=".srt,.vtt,application/x-subrip,text/vtt";fileInput.hidden=true;fileInput.setAttribute("aria-label","Choose caption sidecar");
  const vtt=button("Export VTT","",()=>exportAs("vtt"));
  const srt=button("Export SRT","",()=>exportAs("srt"));
  toolbar.append(add,importButton,vtt,srt,fileInput);
  const formatNote=node("p","cut-cap-format","Plain text only. No styled captions, positioning, effects, or speech transcription.");
  const status=node("p","cut-cap-status");status.setAttribute("role","status");status.setAttribute("aria-live","polite");status.hidden=true;

  const importPanel=node("section","cut-cap-confirm");importPanel.hidden=true;
  importPanel.setAttribute("aria-label","Confirm caption import");
  const importSummary=node("p");
  const importConfirm=button("Replace caption lane","cut-cap-primary",()=>commitImport());
  const importCancel=button("Cancel","",()=>{pendingImport=null;renderControls();show("Import cancelled.");});
  importPanel.append(importSummary,importConfirm,importCancel);

  const previewPanel=node("section","cut-cap-preview");previewPanel.setAttribute("aria-label","Current caption preview");
  const meta=node("div","cut-cap-preview-meta"), metaLabel=node("span","cut-cap-kicker","AT PLAYHEAD");
  const time=node("span","cut-cap-time","00:00:00.000");
  meta.append(metaLabel,time);
  const stage=node("div","cut-cap-preview-stage");
  const preview=node("p","cut-cap-preview-text","No caption at playhead");
  preview.setAttribute("aria-label","Current caption text");
  stage.append(preview);previewPanel.append(meta,stage);
  const ruler=node("div","cut-cap-ruler");
  const graphic=node("div","cut-cap-graphic");
  const canvas=node("canvas","cut-cap-canvas");canvas.width=1200;canvas.height=42;canvas.setAttribute("aria-hidden","true");
  const playLine=node("span","cut-cap-playline");playLine.setAttribute("aria-hidden","true");
  graphic.append(canvas,playLine);
  const seekLabel=node("label","cut-cap-seek-label","Seek caption playhead");seekLabel.htmlFor=prefix+"-seek";
  const slider=node("input","cut-cap-slider");slider.type="range";slider.id=prefix+"-seek";slider.setAttribute("aria-label","Seek caption playhead");slider.min="0";slider.step="1";slider.max="0";slider.value="0";
  const seekRow=node("div","cut-cap-seek-row");
  const endTime=node("span","cut-cap-time","00:00:00.000");
  const jumpStart=button("Start","",()=>seekTo(0));
  const jumpEnd=button("End","",()=>seekTo(current?.durationMs??0));
  seekRow.append(jumpStart,seekLabel,slider,jumpEnd,endTime);ruler.append(graphic,seekRow);

  const work=node("div","cut-cap-work");
  const listPane=node("section","cut-cap-listpane");listPane.setAttribute("aria-label","Caption list");
  const listTop=node("div","cut-cap-listtop");
  const listTitle=node("h3","cut-cap-subtitle","Caption list"), count=node("span","cut-cap-count","0 captions");listTop.append(listTitle,count);
  const filterLabel=node("label","cut-cap-sr","Search caption text or time");filterLabel.htmlFor=prefix+"-filter";
  const filter=node("input","cut-cap-filter");filter.type="search";filter.id=prefix+"-filter";filter.placeholder="Search text or time…";filter.maxLength=160;
  const list=node("ol","cut-cap-list");list.setAttribute("aria-label","Captions in this page");
  const empty=node("p","cut-cap-empty");
  const pager=node("div","cut-cap-pager"),prev=button("Previous","",()=>{page=Math.max(0,page-1);renderList();});
  const pageText=node("span","cut-cap-page","Page 1 of 1"),next=button("Next","",()=>{page++;renderList();});
  pager.append(prev,pageText,next);listPane.append(listTop,filterLabel,filter,list,empty,pager);

  const editPane=node("section","cut-cap-editpane");editPane.setAttribute("aria-label","Caption editor");
  const editorTitle=node("h3","cut-cap-subtitle","Edit caption");
  const placeholder=node("p","cut-cap-placeholder","Select a line or add a caption in a free gap.");
  const form=node("form","cut-cap-form");form.noValidate=true;form.hidden=true;
  const draftLabel=node("p","cut-cap-draft-label");
  const editorHint=node("p","cut-cap-editor-hint","Time format: HH:MM:SS.mmm. Keep start and end within this project.");editorHint.id=prefix+"-timehint";
  const timeFields=node("div","cut-cap-timefields");
  function timeField(label,key,fn) {
    const wrap=node("div","cut-cap-timefield");
    const l=node("label","cut-cap-label",label);l.htmlFor=prefix+"-"+key;
    const i=node("input","cut-cap-input");i.type="text";i.inputMode="decimal";i.id=l.htmlFor;i.autocomplete="off";i.spellcheck=false;i.maxLength=12;
    i.placeholder="00:00:00.000";i.setAttribute("aria-describedby",editorHint.id);
    const use=button("Use playhead","cut-cap-small",fn);
    use.setAttribute("aria-label","Set "+label.toLowerCase()+" to playhead");
    wrap.append(l,i,use);timeFields.append(wrap);return {input:i,use};
  }
  const start=timeField("Start","start",()=>setDraftTime("start"));
  const end=timeField("End","end",()=>setDraftTime("end"));
  const textLabel=node("label","cut-cap-label","Caption text");textLabel.htmlFor=prefix+"-text";
  const textArea=node("textarea","cut-cap-textarea");textArea.id=textLabel.htmlFor;textArea.rows=4;textArea.spellcheck=true;textArea.placeholder="Write the caption…";textArea.maxLength=500;
  const counter=node("p","cut-cap-counter","0 / 500 UTF-8 bytes · 1 / 4 lines");
  counter.id=prefix+"-counter";textArea.setAttribute("aria-describedby",counter.id);
  const formActions=node("div","cut-cap-formactions");
  const save=node("button","cut-cap-button cut-cap-primary","Save caption");save.type="submit";save.title="Save caption (Ctrl/⌘+Enter)";
  save.setAttribute("aria-keyshortcuts","Control+Enter Meta+Enter");
  const discard=button("Discard draft","",()=>discardDraft());
  const remove=button("Remove caption","cut-cap-danger",()=>{pendingRemove=true;renderControls();});
  const jump=button("Jump to start","",()=>{if(draft?.kind==="replace"&&current)seekTo(current.track.cues[draft.index]?.startMs);});
  formActions.append(save,discard,jump,remove);
  form.append(draftLabel,editorHint,timeFields,textLabel,textArea,counter,formActions);
  const removePanel=node("section","cut-cap-confirm");removePanel.hidden=true;removePanel.setAttribute("aria-label","Confirm caption removal");
  const removeSummary=node("p",null,"Remove this caption from the saved lane? Existing media is unaffected.");
  const removeConfirm=button("Confirm removal","cut-cap-danger",()=>confirmRemove());
  const removeCancel=button("Cancel","",()=>{pendingRemove=false;renderControls();});
  removePanel.append(removeSummary,removeConfirm,removeCancel);
  editPane.append(editorTitle,placeholder,form,removePanel);
  work.append(listPane,editPane);
  region.append(head,toolbar,formatNote,status,importPanel,previewPanel,ruler,work);
  host.appendChild(region);

  let current=null,playhead=0,selected=-1,page=0,draft=null,stale=false,busy=false,dead=false;
  let pendingImport=null,pendingRemove=false,filtered=[],previewIndex=-2;

  function show(message,error=false) {
    status.textContent=message||"";status.hidden=!message;
    status.dataset.severity=error?"error":"status";
  }
  function report(error) {try{onError(error);}catch{}}
  function reject(error) {report(error);show(errText(error),true);}
  function dirty() {
    if(!draft)return false;
    return draft.kind==="insert"||start.input.value!==draft.startText||end.input.value!==draft.endText||
      textArea.value!==draft.text;
  }
  function canEdit() {return !!current&&!dead&&!busy&&current.capabilities.edit&&typeof onChange==="function";}
  function canImport() {return !!current&&!dead&&!busy&&current.capabilities.import&&typeof onImport==="function";}
  function canExport() {return !!current&&!dead&&!busy&&current.capabilities.export&&typeof onExport==="function";}
  function copySnapshot() {return snapshot(getSnapshot());}
  function equalRevision(a,b) {return a&&b&&a.revision===b.revision&&a.durationMs===b.durationMs&&sameTrack(a.track,b.track);}
  function isStale(next) {return !!current&&!equalRevision(current,next);}
  function accept(next,clear=false) {
    const changed=isStale(next)||!current;
    const preserve=!clear&&!!draft&&dirty();
    if(changed) {
      if(preserve){stale=true;show("The project or caption revision changed. Your unsaved draft was not applied. Discard it or copy its text before editing the new lane.",true);}
      else {draft=null;selected=-1;stale=false;pendingRemove=false;}
      if(pendingImport){pendingImport=null;show("The project changed. Choose the sidecar again before importing.",true);}
    }
    current=next;playhead=next.playheadMs;previewIndex=-2;
    if(changed||clear){renderTrack();renderForm();}
    else {renderPreview();renderControls();}
  }
  function refresh() {
    if(dead)return false;
    try {accept(copySnapshot());return true;}
    catch(error){
      if(draft&&dirty())stale=true;
      current=null;playhead=0;pendingImport=null;pendingRemove=false;previewIndex=-2;
      renderTrack();renderForm();reject(error);return false;
    }
  }
  function fresh(expected) {
    const next=copySnapshot();
    if(!current||next.revision!==expected||!equalRevision(current,next)) {
      accept(next);throw new CaptionError("stale","The caption lane changed. Review the current revision before trying again.");
    }
    return next;
  }
  function renderTrack() {
    endTime.textContent=formatTime(current?.durationMs??0);
    slider.max=String(current?.durationMs??0);drawLane();renderList();renderPreview();renderControls();
  }
  function drawLane() {
    const ctx=canvas.getContext("2d");if(!ctx)return;
    const W=canvas.width,H=canvas.height;ctx.clearRect(0,0,W,H);
    ctx.fillStyle="#222a38";ctx.fillRect(0,3,W,H-6);
    if(!current?.durationMs)return;
    const dur=current.durationMs;
    ctx.fillStyle="#394658";
    for(let i=0;i<=10;i++)ctx.fillRect(Math.round(i*W/10),0,1,H);
    current.track.cues.forEach((cue,i)=>{
      ctx.fillStyle=i===selected?"#e6c481":"#759ac4";
      const x=cue.startMs/dur*W, width=(cue.endMs-cue.startMs)/dur*W;
      ctx.fillRect(x,6,Math.max(1,width-1),H-12);
    });
  }
  function renderPreview() {
    const ms=current?Math.min(playhead,current.durationMs):0, i=current?activeIndex(current.track,ms):-1;
    time.textContent=formatTime(ms);slider.value=String(ms);
    slider.setAttribute("aria-valuetext",formatTime(ms));
    playLine.style.left=(current?.durationMs?ms/current.durationMs*100:0)+"%";
    if(i!==previewIndex) {
      previewIndex=i;
      preview.textContent=i<0?"No caption at playhead":current.track.cues[i].text;
      preview.classList.toggle("cut-cap-no-cue",i<0);
      for(const b of list.querySelectorAll("[data-index]"))b.classList.toggle("cut-cap-playing",Number(b.dataset.index)===i);
    }
  }
  function setPlayhead(ms) {
    if(dead||!current||!Number.isSafeInteger(ms)||ms<0||ms>current.durationMs)return false;
    playhead=ms;renderPreview();updateAdd();return true;
  }
  function seekTo(ms) {
    if(!current||busy||typeof onSeek!=="function"||!Number.isSafeInteger(ms)||ms<0||ms>current.durationMs)return;
    const previous=playhead;
    try {
      setPlayhead(ms);
      const result=onSeek(ms);
      if(result&&typeof result.then==="function")Promise.resolve(result).catch(error=>{if(!dead){refresh();reject(error);}});
    } catch(error){setPlayhead(previous);reject(error);}
  }
  function renderList() {
    const q=filter.value.trim().normalize("NFKC").toLocaleLowerCase("en");
    const cues=current?.track.cues??[];
    filtered=cues.map((cue,index)=>({cue,index})).filter(({cue})=>!q||
      (cue.text+" "+formatTime(cue.startMs)+" "+formatTime(cue.endMs)).normalize("NFKC").toLocaleLowerCase("en").includes(q));
    const pages=Math.max(1,Math.ceil(filtered.length/PAGE));page=Math.min(Math.max(0,page),pages-1);
    count.textContent=q?filtered.length+" of "+cues.length:cues.length+(cues.length===1?" caption":" captions");
    const frag=doc.createDocumentFragment();
    for(const {cue,index} of filtered.slice(page*PAGE,(page+1)*PAGE)) {
      const li=node("li"), b=node("button","cut-cap-row");b.type="button";b.dataset.index=String(index);
      b.setAttribute("aria-current",String(index===selected));
      b.setAttribute("aria-label","Caption "+(index+1)+". "+formatTime(cue.startMs)+" to "+formatTime(cue.endMs)+". "+cue.text);
      b.classList.toggle("cut-cap-playing",index===previewIndex);
      const line=node("span","cut-cap-rowtop");
      line.append(node("span","cut-cap-index",String(index+1).padStart(2,"0")),node("span","cut-cap-rowtime",formatTime(cue.startMs)+" → "+formatTime(cue.endMs)));
      b.append(line,node("span","cut-cap-rowtext",cue.text));b.disabled=busy;li.append(b);frag.append(li);
    }
    list.replaceChildren(frag);
    empty.hidden=filtered.length>0;
    empty.textContent=!current?"Caption lane unavailable.":q?"No matching captions.":"No captions yet. Add one in a free gap or import a sidecar.";
    pageText.textContent="Page "+(page+1)+" of "+pages;prev.disabled=busy||page===0;next.disabled=busy||page>=pages-1;
  }
  function renderForm() {
    form.hidden=!draft;placeholder.hidden=!!draft;
    if(draft) {
      draftLabel.textContent=draft.kind==="insert"?"New caption":"Caption "+(draft.index+1);
      start.input.value=draft.startText;end.input.value=draft.endText;textArea.value=draft.text;
      if(draft.edits){start.input.value=draft.edits.start;end.input.value=draft.edits.end;textArea.value=draft.edits.text;}
    }
    renderControls();
  }
  function updateCounter() {
    const bytes=byteLength(textArea.value), lines=textArea.value.split("\n").length;
    counter.textContent=bytes+" / "+MAX_CUE_TEXT+" UTF-8 bytes · "+lines+" / 4 lines";
    counter.classList.toggle("cut-cap-over",bytes>MAX_CUE_TEXT||lines>4);
  }
  function updateAdd() {
    const blocked=!canEdit()||dirty()||!!pendingImport||!!pendingRemove||!suggestAt(current?.track??{cues:[]},current?.durationMs??0,playhead);
    if(add.disabled!==blocked)add.disabled=blocked;
    add.title=blocked?"Move to a free gap and save or discard any unsaved draft.":"Create a draft starting at the playhead";
  }
  function renderControls() {
    const hasDraft=!!draft,blocked=busy||stale||!current, unsaved=dirty();
    updateAdd();
    importButton.disabled=!canImport()||unsaved||!!pendingRemove||!!pendingImport;
    const exportBlocked=!canExport()||unsaved||!current?.track.cues.length;
    vtt.disabled=exportBlocked; srt.disabled=exportBlocked||!current||!srtTextPortable(current.track);
    srt.title=current&&!srtTextPortable(current.track)?"SRT cannot safely preserve angle brackets. Export WebVTT instead.":"Export saved plain SRT captions";
    formatNote.textContent=current&&!srtTextPortable(current.track)
      ?"Plain text only; angle brackets are literal. Export WebVTT to preserve them. Styled, positioned or annotated captions are unsupported."
      :"Plain text only. Styled, positioned or annotated captions and automatic transcription are unsupported.";
    slider.disabled=!current||busy||typeof onSeek!=="function"||!current.durationMs;
    jumpStart.disabled=slider.disabled;jumpEnd.disabled=slider.disabled;
    for(const input of [start.input,end.input,textArea,start.use,end.use])input.disabled=blocked||!canEdit();
    save.disabled=!hasDraft||blocked||!canEdit()||!!pendingRemove||!unsaved;
    discard.disabled=!hasDraft||busy;
    jump.disabled=!hasDraft||draft.kind!=="replace"||stale||busy||typeof onSeek!=="function";
    remove.disabled=!hasDraft||draft.kind!=="replace"||blocked||!canEdit()||unsaved||pendingRemove;
    removePanel.hidden=!pendingRemove;
    removeConfirm.disabled=busy||stale||!canEdit();removeCancel.disabled=busy;
    importPanel.hidden=!pendingImport;
    if(pendingImport)importSummary.textContent="Import "+pendingImport.file.name+" as plain "+pendingImport.format.toUpperCase()+"? This replaces all "+(current?.track.cues.length??0)+" saved captions only after host validation.";
    importConfirm.disabled=!pendingImport||!canImport();importCancel.disabled=busy;
    filter.disabled=busy;
    for(const b of list.querySelectorAll("[data-index]"))b.disabled=busy;
    const pages=Math.max(1,Math.ceil(filtered.length/PAGE));prev.disabled=busy||page===0;next.disabled=busy||page>=pages-1;
    updateCounter();
  }
  function draftFor(cue,kind,index) {
    return {kind,index,revision:current.revision,startText:formatTime(cue.startMs),endText:formatTime(cue.endMs),text:cue.text};
  }
  function selectCue(index,force=false) {
    if(!current||busy||!Number.isSafeInteger(index)||index<0||index>=current.track.cues.length)return;
    if(!force&&dirty()){if(draft.kind==="replace"&&draft.index===index)return;show("Save or discard your current draft before selecting another caption.",true);return;}
    pendingRemove=false;draft=draftFor(current.track.cues[index],"replace",index);selected=index;stale=false;
    renderList();drawLane();renderForm();show("");
  }
  function beginAdd() {
    if(!canEdit()||dirty()||pendingImport||pendingRemove)return;
    const gap=suggestAt(current.track,current.durationMs,playhead);
    if(!gap){show("Move the playhead to an unoccupied interval before adding a caption.",true);return;}
    draft=draftFor(gap,"insert",-1);selected=-1;stale=false;
    renderList();drawLane();renderForm();show("Draft only. Save to add it to the caption lane.");
    textArea.focus();
  }
  function discardDraft() {
    if(busy)return;
    draft=null;stale=false;pendingRemove=false;selected=-1;
    renderList();drawLane();renderForm();show("Draft discarded. Saved captions are unchanged.");
  }
  function setDraftTime(which) {
    if(!draft||stale||!canEdit())return;
    (which==="start"?start.input:end.input).value=formatTime(playhead);
    rememberEdits();renderControls();
  }
  function rememberEdits() {
    if(draft)draft.edits={start:start.input.value,end:end.input.value,text:textArea.value};
  }
  function operationFromDraft() {
    const cue={startMs:parseTime(start.input.value),endMs:parseTime(end.input.value),text:textArea.value};
    return draft.kind==="insert"?{type:"insert",cue}:{type:"replace",index:draft.index,cue};
  }
  async function commit(operation,expected) {
    if(!canEdit()||stale||busy)return false;
    let before,predicted;
    try{before=fresh(expected);if(!before.capabilities.edit)throw new CaptionError("disabled","Caption editing is not available.");predicted=applyOperation(before.track,before.durationMs,operation);}
    catch(error){reject(error);renderControls();return false;}
    busy=true;renderControls();show("Saving caption revision…");
    try {
      const payload=Object.freeze({...operation,...(operation.cue?{cue:Object.freeze({...operation.cue})}:{})});
      await onChange(payload,expected);
      if(dead)return false;
      const after=copySnapshot();
      if(after.revision===expected||after.durationMs!==before.durationMs||!sameTrack(after.track,predicted.track))
        throw new CaptionError("host-revision","The host did not confirm the expected caption revision. Review the refreshed lane before continuing.");
      draft=null;pendingRemove=false;stale=false;selected=-1;
      current=null;busy=false;accept(after,true);
      if(operation.type!=="remove") {
        const i=predicted.index;
        const filteredIndex=filtered.findIndex(x=>x.index===i);
        if(filteredIndex>=0){page=Math.floor(filteredIndex/PAGE);}
        selectCue(i,true);
      }
      show(operation.type==="remove"?"Caption removed from the saved lane.":"Caption saved to the current revision.");
      return true;
    } catch(error){if(!dead){busy=false;refresh();reject(error);}return false;}
    finally{if(!dead){busy=false;renderControls();}}
  }
  async function confirmRemove() {
    if(!pendingRemove||!draft||draft.kind!=="replace"||dirty()||stale)return;
    await commit({type:"remove",index:draft.index},draft.revision);
  }
  async function commitImport() {
    if(!pendingImport||!canImport()||dirty()||busy)return;
    const request=pendingImport;
    try{const now=fresh(request.revision);if(!now.capabilities.import)throw new CaptionError("disabled","Caption import is unavailable.");}
    catch(error){pendingImport=null;renderControls();reject(error);return;}
    busy=true;show("Validating sidecar in the local host…");renderControls();
    try {
      const duration=current.durationMs;
      const receipt=await onImport(request.file,request.format,request.revision);
      if(dead)return;
      const after=copySnapshot();
      // Sidecar decoding is entirely host-owned. Unlike a single known edit
      // the UI cannot predict its resulting track. Require the accepted
      // revision receipt, not merely an unrelated change of project.
      if(!receipt||typeof receipt.revision!=="string"||receipt.revision!==after.revision||
         after.revision===request.revision||after.durationMs!==duration)
        throw new CaptionError("host-revision","The host did not confirm the expected imported caption revision. Review the current lane.");
      pendingImport=null;draft=null;selected=-1;stale=false;current=null;busy=false;
      page=0;filter.value="";accept(after,true);show("Caption sidecar imported into the saved lane.");
    } catch(error){if(!dead){busy=false;pendingImport=null;refresh();reject(error);}}
    finally{if(!dead){busy=false;renderControls();}}
  }
  async function exportAs(format) {
    if(!canExport()||busy||dirty()||!current.track.cues.length||format==="srt"&&!srtTextPortable(current.track))return;
    try {
      const revision=current.revision, now=fresh(revision);
      if(!now.capabilities.export)throw new CaptionError("disabled","Caption export is unavailable.");
      busy=true;renderControls();show("Requesting "+format.toUpperCase()+" export of the saved revision…");
      await onExport(format,revision);
      if(!dead)show(format.toUpperCase()+" export request completed by the host.");
    } catch(error){if(!dead)reject(error);}
    finally{if(!dead){busy=false;refresh();}}
  }

  listen(filter,"input",()=>{page=0;renderList();});
  listen(list,"click",event=>{
    const b=event.target.closest?.("[data-index]");
    if(!b||!list.contains(b))return;
    const index=Number(b.dataset.index);
    selectCue(index);
    // Re-rendering the list replaces its button. Keep keyboard focus on
    // the actual selected row rather than losing it to the document body.
    if(selected===index)list.querySelector('[data-index="'+index+'"]')?.focus({preventScroll:true});
  });
  listen(slider,"input",()=>seekTo(Number(slider.value)));
  for(const input of [start.input,end.input,textArea])listen(input,"input",()=>{rememberEdits();pendingRemove=false;renderControls();});
  listen(form,"keydown",event=>{
    if(event.defaultPrevented||event.isComposing||event.repeat||event.altKey||event.shiftKey||
       !(event.ctrlKey||event.metaKey)||event.key!=="Enter"||save.disabled)return;
    event.preventDefault();event.stopPropagation();form.requestSubmit(save);
  });
  listen(form,"submit",event=>{
    event.preventDefault();if(!draft||!dirty()||stale||busy)return;
    try{void commit(operationFromDraft(),draft.revision);}catch(error){reject(error);}
  });
  listen(fileInput,"change",()=>{
    const file=fileInput.files?.[0];fileInput.value="";
    if(!file||!canImport()||dirty())return;
    try{
      const next=fresh(current.revision);const format=sidecarFormat(file.name,file.size);
      pendingImport={file,format,revision:next.revision};renderControls();show("Review the import before replacing the saved caption lane.");
      importConfirm.focus();
    }catch(error){reject(error);}
  });
  refresh();
  return Object.freeze({
    refresh,setPlayhead,
    destroy(){if(dead)return;dead=true;signal.abort();region.remove();draft=null;current=null;pendingImport=null;filtered=[];}
  });
}
