import {icon,mountIcons} from './icons.js'
import {num,clamp,frameTime,rational,timecode,seconds,dB,segments,segmentAt,sourceRange,sourceFrameAt,sourceAlias,safeLocalPath,uuid} from './editor-model.js'
import {call,attachment,saveBlob,HostError,captionState,captionAttachment} from './api.js'
import {Preview} from './preview.js'
import {mountCommandDeck} from './commands/command-deck.mjs'
import {VisualCache,thumbnail as spriteThumbnail,filmstrip,waveform} from './visuals.js'
import {mountCaptionLane} from './captions/caption-lane.mjs'
import {snapshot as validateCaptionSnapshot,activeIndex,CaptionError} from './captions/caption-model.mjs'
const $=s=>document.querySelector(s),$$=s=>Array.from(document.querySelectorAll(s)),modal=$('#modal')
const esc=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))
const el=(tag,props={},...children)=>{const e=document.createElement(tag);for(const [k,v] of Object.entries(props))if(k==='class')e.className=v;else if(k==='text')e.textContent=v;else e.setAttribute(k,v);for(const c of children)e.append(c);return e}
mountIcons()
let state=null,doc=null,plan=null,media=[],active='',asset='',frame=0,mode='timeline',zoom=1,busy=false,job=null,controller=null,returnFocus=null,feedbackTimer
let dragID='',assetSignature='',lastTrackWidth=0,pickerIntent=null,deck=null,deckSignature='',visualScheduled=0
let captionLane=null,captionData=null,captionSerial=0,captionAbort=null,packReceipt=null,companionIntent=null
const cap=k=>Boolean(state?.capabilities?.[k])
const total=()=>plan?.frames||0, fps=()=>num(doc?.frameRate)||30
const clip=id=>doc?.clips?.find(c=>c.id===id)
const source=id=>doc?.sources?.find(s=>s.assetId===id)
const view=id=>media.find(s=>s.assetId===id)
const alias=id=>sourceAlias(Math.max(0,(doc?.sources||[]).findIndex(s=>s.assetId===id)))
const title=id=>view(id)?.title||('Source '+alias(id))
const audioOnly=id=>!!source(id)?.audio&&!source(id)?.video
const seg=()=>segments(plan).find(s=>s.clipId===active)
const revision=()=>state?.snapshot?.revisionId||''
const workspace=s=>s?.workspaceId||s?.snapshot?.projectId||''
function message(text,error=false){clearTimeout(feedbackTimer);const f=$('#feedback');f.classList.toggle('error',error);$('#feedbackText').textContent=text;f.hidden=false;if(!error)feedbackTimer=setTimeout(()=>f.hidden=true,5000)}
$('#dismissFeedback').onclick=()=>$('#feedback').hidden=true
function saved(text,kind=''){const s=$('#saveState');s.className='save-state'+(kind?' is-'+kind:'');s.replaceChildren(el('span',{class:'status-dot'}),text)}
function updateControls(){
 const ready=!!state,locked=busy||!!job,e=ready&&!locked,c=clip(active),s=seg(),editable=e&&cap('edit')
 $('#projectMenu').disabled=!e;$('#importMedia').disabled=!e||(!cap('import')&&!cap('audioImport'));$('#emptyImport').disabled=!e||!cap('import')
 $('#undo').disabled=!e||!cap('undo')||state?.canUndo===false||state?.undoAvailable===false
 $('#redo').disabled=!e||!cap('redo')||state?.canRedo===false||state?.redoAvailable===false
 $('#save').disabled=!e;$('#export').disabled=!e
 $('#suiteGuide').disabled=locked
 const canPlay=e&&mode!=='audio'&&cap('preview')&&preview.total()>0&&(!preview.asset||view(preview.asset)?.available!==false)
 $('#play').disabled=!canPlay;for(const b of $$('[data-transport]'))b.disabled=!canPlay
 $('#split').disabled=!editable||mode!=='timeline'||!s||frame<=s.outputFirstFrame||frame>=s.outputEndFrame||!source(c?.assetId)?.video?.frameRate
 $('#insertClip').disabled=!editable||!cap('insert')||mode!=='source'||!source(asset)?.video||view(asset)?.available!==true
 $('#setVoiceover').disabled=!editable||!cap('voiceover')||!total()||!audioOnly(asset)||view(asset)?.available!==true
 $('#showVoiceover').hidden=!cap('voiceover');$('#showVoiceover').disabled=!e||!cap('voiceover');$('#voiceoverCount').textContent=doc?.voiceover?'1':''
 $('#showInspector').disabled=!active;$('#clipList').disabled=!editable||!(doc?.clips?.length);$('#zoomOut').disabled=!total()||zoom<=1;$('#zoomIn').disabled=!total()||zoom>=8
 for(const b of $$('#inspector button,#inspector input'))b.disabled=!editable||b.dataset.blocked==='true'
 const ruler=$('#ruler');ruler.tabIndex=total()&&!locked?0:-1;ruler.setAttribute('aria-disabled',String(!total()||locked))
 $('#commands').disabled=locked
 $('#showCaptions').hidden=!cap('captions');$('#showCaptions').disabled=!e||!cap('captions');$('#captionUndo').disabled=!e||!captionData?.canUndo;$('#captionRedo').disabled=!e||!captionData?.canRedo;$('#captionCount').textContent=state?.captionCount?String(state.captionCount):'';for(const id of ['#captionCompanionImport','#captionCompanionExport']){$(id).hidden=!cap('captionCompanion');$(id).disabled=!e||!captionData||!cap('captionCompanion')}
 const sig=[revision(),active,asset,mode,!!locked,$('#split').disabled,$('#play').disabled].join('|')
 if(deck?.isOpen&&sig!==deckSignature){deckSignature=sig;deck.refresh()}
}
const preview=new Preview($('#preview'),{
 voiceElement:$('#voicePreview'),onVoiceStatus(kind){if(mode==='timeline'){const label=kind==='approximate'?'Browser preview · approximate voiceover sync':kind==='unavailable'?'Browser preview · voiceover unavailable':kind==='muted'?'Browser preview · voiceover muted':'Browser preview · local selected source';if($('#previewNote').textContent!==label)$('#previewNote').textContent=label}},
 onTime(f,n,m,id){
  if(mode==='audio')stopSourceAudio();frame=f;mode=m
  if(m==='timeline'&&id&&active!==id){active=id;asset=clip(id)?.assetId||'';highlight();renderInspector()}
  visualTime()
 },
 onPlaying(value){$('#play').innerHTML=icon(value?'pause':'play');$('#play').setAttribute('aria-label',value?'Pause':'Play')},
 onSource(id,s,m){
  $('#audioSourcePanel').hidden=true;$('#monitorHeading').textContent=m==='source'?'Source monitor':'Program monitor';$('#preview').setAttribute('aria-label',(m==='source'?'Source video preview: ':'Timeline video preview: ')+title(id))
  $('#monitorMode').textContent=m==='source'?'MEDIA '+alias(id):'SEQUENCE 01'
  $('#monitorSource').textContent=alias(id)+' · '+title(id)+(s?' · '+timecode(s.outputFirstFrame,fps()):'')
  $('#previewBadge').textContent=m==='source'?'SOURCE PREVIEW':'LOCAL PREVIEW'
  $('#previewNote').textContent=m==='source'?'Source preview · timeline unchanged':'Browser preview · local selected source'
 },
 onStatus(kind){
  const empty=$('#previewEmpty');empty.hidden=kind==='ready';$('#emptyImport').hidden=kind!=='empty'||!cap('import')
  if(kind==='empty'){$('#previewHeadline').textContent='Start with a shot.';$('#previewSub').textContent=cap('import')?'Choose a local MP4 or MOV file to begin.':'No editable footage in the current timeline.';$('#monitorSource').textContent='NO SOURCE'}
  else if(kind==='loading'){$('#previewHeadline').textContent='Opening local source…';$('#previewSub').textContent='Preparing the browser preview.'}
  else if(kind==='unavailable'){$('#previewHeadline').textContent='Preview unavailable';$('#previewSub').textContent='Try a supported local source. Edits remain in your saved project.'}
 },
 onError:t=>message(t,true)
})
function visualTime(){
 const code=timecode(frame,fps()),duration=timecode(preview.total(),fps())
 $('#timecode').textContent=code;$('#elapsed').textContent=code;$('#duration').textContent=duration
 $('#playhead').hidden=mode!=='timeline'||!total()
 $('#playhead').style.left=(total()?clamp(frame/total()*100,0,99.999):0)+'%'
 const ruler=$('#ruler');ruler.setAttribute('aria-valuemax',String(Math.max(0,total()-1)));ruler.setAttribute('aria-valuenow',String(mode==='timeline'?frame:0));ruler.setAttribute('aria-valuetext',mode==='timeline'?code:'Source preview; timeline unchanged')
 updateCaptionPreview();updateControls()
}
function captionTime(){return mode==='timeline'?Math.min(captionData?.durationMs||0,Math.floor(frame*1000/fps())):0}
function currentCaptionSnapshot(){
 if(!captionData)throw new CaptionError('unavailable','The saved caption track is not loaded. Review the current timeline revision.')
 return {...captionData,playheadMs:captionTime(),capabilities:{...captionData.capabilities,edit:!busy&&!job&&!!captionData.capabilities.edit,import:!busy&&!job&&!!captionData.capabilities.import,export:!busy&&!job&&!!captionData.capabilities.export}}
}
function updateCaptionPreview(){
 const overlay=$('#captionOverlay'),ms=captionTime()
 if(!captionData||mode!=='timeline'){overlay.hidden=true;overlay.textContent='';captionLane?.setPlayhead(ms);return}
 const i=activeIndex(captionData.track,ms),text=i>=0?captionData.track.cues[i].text:''
 if(overlay.textContent!==text)overlay.textContent=text
 overlay.hidden=!text;captionLane?.setPlayhead(ms)
}
function acceptCaptionData(value,visible){
 if(value?.timelineRevision!==visible||!/^[a-f0-9]{64}$/.test(value.revision||'')||!value.track)throw new CaptionError('host-revision','The local host did not confirm the expected caption revision.')
 const verified=validateCaptionSnapshot({...value,playheadMs:0})
 captionData={...value,...verified};state.captionRevision=captionData.revision;state.captionCount=captionData.track.cues.length
 $('#captionLoad').hidden=true
 updateCaptionPreview();updateControls()
}
async function loadCaptions(different=false){
 const serial=++captionSerial,visible=revision(),slot=workspace(state)
 captionAbort?.abort();captionAbort=null;captionData=null
 updateCaptionPreview()
 if(!cap('captions')){$('#captionPanel').hidden=true;$('#showCaptions').setAttribute('aria-expanded','false');captionLane?.destroy();captionLane=null;return}
 $('#captionLoad').hidden=false;$('#captionLoad').textContent='Loading saved caption track…'
 if(different)captionLane?.refresh()
 const c=new AbortController();captionAbort=c
 try{
  const value=await captionState(visible,c.signal)
  if(serial!==captionSerial||visible!==revision()||slot!==workspace(state))return
  acceptCaptionData(value,visible)
  if(!$('#captionPanel').hidden)mountCaptions()
  captionLane?.refresh()
 }catch(e){
  if(c.signal.aborted||serial!==captionSerial)return
  $('#captionLoad').textContent='Caption track unavailable. Reopen the workspace or review the new timeline revision.'
  captionData=null;captionLane?.refresh();updateCaptionPreview()
 }finally{if(captionAbort===c)captionAbort=null}
}
function mountCaptions(){
 if(captionLane||!captionData)return
 captionLane=mountCaptionLane($('#captionWorkspace'),{
  getSnapshot:currentCaptionSnapshot,
  onSeek(ms){preview.pause();preview.timeline(clamp(Math.floor(ms*fps()/1000),0,Math.max(0,total()-1)),false)},
  onChange(op,expected){return captionMutation('edit',{action:op.type,...(op.cue?{cue:op.cue}:{}),...(Number.isSafeInteger(op.index)?{index:op.index}:{})},expected)},
  onImport(file,format,expected){return captionMutation('import',{file,format},expected)},
  onExport(format,expected){return downloadCaption(format,expected)},
  onError(e){if(e?.code!=='unavailable')message(e?.message||'Caption operation unavailable.',true)}
 })
}
function openCaptions(){
 if(!state||busy||job||!cap('captions'))return
 $('#captionPanel').hidden=false;$('#showCaptions').setAttribute('aria-expanded','true');mountCaptions();captionLane?.refresh()
 if(!captionData)void loadCaptions()
 $('#captionPanel').scrollIntoView({block:'start'});$('#closeCaptions').focus({preventScroll:true})
}
function closeCaptions(){
 // Keep the mounted draft in memory until explicitly discarded or saved;
 // closing the workspace is not silently deleting unsaved text.
 $('#captionPanel').hidden=true;$('#showCaptions').setAttribute('aria-expanded','false');$('#showCaptions').scrollIntoView({block:'nearest'});$('#showCaptions').focus({preventScroll:true})
}
$('#showCaptions').onclick=openCaptions;$('#closeCaptions').onclick=closeCaptions
$('#captionMonitor').onclick=()=>{$('#monitorPanel').scrollIntoView({block:'start'});$('#monitorPanel').focus({preventScroll:true})}
async function captionMutation(kind,fields,expected){
 const visible=revision()
 if(!state||busy||job||captionData?.revision!==expected||!cap('captions'))throw new CaptionError('stale','Review the saved caption revision before changing it.')
 preview.pause();captionAbort?.abort();captionSerial++;busy=true;updateControls();saved('Saving caption…','busy')
 try{
  let body
  if(kind==='import'||kind==='companion/import'){body=new FormData();body.append('revisionId',visible);body.append('captionRevision',expected);if(kind==='import')body.append('format',fields.format);body.append('file',fields.file,fields.file.name)}
  else body={revisionId:visible,captionRevision:expected,...fields}
  const result=await call('captions/'+kind,{method:'POST',body})
  acceptCaptionData(result,visible);saved('Saved locally')
  return {revision:result.revision}
 }catch(e){
  saved('Not saved','error')
  if(e.status===409)await refresh('Caption revision changed. Review the refreshed workspace before retrying.')
  else void loadCaptions()
  throw new CaptionError(e.status===409?'stale':'host-error',e.message)
 }finally{busy=false;updateControls()}
}
async function downloadCaption(format,expected){
 const visible=revision()
 if(!captionData||captionData.revision!==expected||busy||job)throw new CaptionError('stale','Review the saved caption revision before exporting.')
 job='caption-download';updateControls()
 try{const blob=await captionAttachment(visible,expected,format);saveBlob(blob,'CUT-captions.'+format)}
 catch(e){if(e.status===409)await refresh('Caption revision changed. Review before downloading again.');throw new CaptionError(e.status===409?'stale':'host-error',e.message)}
 finally{job=null;updateControls()}
}
for(const [id,action] of [['#captionUndo','undo'],['#captionRedo','redo']])$(id).onclick=async()=>{try{await captionMutation('edit',{action},captionData?.revision);captionLane?.refresh()}catch(e){message(e.message,true)}}

function usablePack(){return packReceipt?.revisionId===revision()&&packReceipt.workspaceId===workspace(state)?packReceipt:null}
function companionExportPrompt(){
 if(!state||busy||job||!cap('captionCompanion')||!captionData)return
 const receipt=usablePack(),visible=revision(),expected=captionData.revision,count=captionData.track.cues.length
 if(!receipt){openDialog('Pack the current project first','CAPTION COMPANION',el('div',{},el('p',{text:'A caption companion is a separate plaintext file bound to one exact verified portable project revision. Pack this visible project first.'}),option('Review editable project','Review original bytes and consent before creating a package.','folder',packMenu)));return}
 openDialog('Bind matching caption companion','CAPTION COMPANION',el('div',{},el('p',{text:'Create a separate .g6caption.json containing '+count+' saved caption'+(count===1?'':'s')+' bound to portable revision '+receipt.portableRevisionId.slice(-6)+'.'}),el('p',{class:'notice',text:'This file is plaintext and not embedded in the .g6project package. Anyone you share it with can read the caption text. Keep the exact matching package with it.'}),el('div',{class:'modal-options'},option('Create verified companion','Confirm the caption track and exact package binding.','file',()=>runCompanionExport(receipt,visible,expected)),option('Cancel','Do not create a companion.','close',closeDialog))))
}
async function runCompanionExport(receipt,visible,expected){
 if(!state||busy||job||!cap('captionCompanion')||visible!==revision()||captionData?.revision!==expected||usablePack()?.sha256!==receipt.sha256)return
 job='companion-export';controller=new AbortController();const c=controller;updateControls();progressDialog('Verify caption companion','Binding and verifying the exact selected plaintext caption track and matching portable project receipt.',c)
 try{
  const result=await call('captions/companion/export',{method:'POST',body:{revisionId:visible,captionRevision:expected,packageSha256:receipt.sha256,confirmed:true},signal:c.signal})
  if(result.revisionId!==visible||result.captionRevision!==expected||result.portableRevisionId!==receipt.portableRevisionId||result.logicalSha256!==receipt.logicalSha256||!safeLocalPath(result.downloadUrl,'/companions/')||!(/^[a-f0-9]{64}$/).test(result.sha256||'')||!Number.isSafeInteger(result.bytes)||result.bytes<1||result.cueCount!==captionData?.track.cues.length)throw Error('The local host did not confirm the matching companion receipt.')
  const a=el('a',{class:'option action',href:result.downloadUrl,download:'CUT.g6caption.json'},el('span',{},el('strong',{text:'Download verified .g6caption.json'}),el('small',{text:result.cueCount+' captions · portable revision '+result.portableRevisionId.slice(-6)})))
  $('#modalTitle').textContent='Verified caption companion';$('#modalBody').replaceChildren(el('p',{text:'Keep this separate matching file with the verified .g6project. It is not transmitted automatically.'}),a,el('p',{class:'notice checksum',text:'SHA-256 '+result.sha256}));a.focus()
 }catch(e){
  if(!c.signal.aborted&&e.status===409)await refresh()
  $('#modalTitle').textContent=c.signal.aborted?'Companion request cancelled':'Companion not created';$('#modalBody').replaceChildren(el('p',{text:c.signal.aborted?'No browser download was started.':e.message}),option('Review current captions','A new explicit binding request is required.','left',()=>{closeDialog();openCaptions()}))
 }finally{controller=null;job=null;updateControls()}
}
function companionImportPrompt(){
 if(!state||busy||job||!cap('captionCompanion')||!captionData)return
 if(!state.imported&&!usablePack()){openDialog('Pack the current project first','CAPTION COMPANION',el('div',{},el('p',{text:'To verify a caption companion for a locally created project, first pack the exact current timeline revision. Imported project packages can verify their own matching companion.'}),option('Review editable project','No hidden package creation or replacement.','folder',packMenu)));return}
 companionIntent={visible:revision(),expected:captionData.revision}
 openDialog('Import matching caption companion','CAPTION COMPANION',el('div',{},el('p',{text:'Select a .g6caption.json associated with this exact verified portable project. The local host checks the project, revision, timeline and caption bytes.'}),el('p',{class:'notice',text:'A matching companion replaces the saved caption lane only after validation and explicit confirmation.'}),el('p',{text:'Use the native file control below to choose one local companion.'})))
 openPicker($('#companionPicker'))
}
$('#companionPicker').onchange=()=>{
 const file=$('#companionPicker').files?.[0],intent=companionIntent;companionIntent=null
 if(!file||!intent)return
 if(!/\.g6caption\.json$/i.test(file.name)||file.size<1||file.size>4*1024*1024){message('Select one non-empty .g6caption.json within the companion size limit.',true);return}
 if(intent.visible!==revision()||intent.expected!==captionData?.revision){message('The current revision changed. Select the file again.',true);return}
 openDialog('Replace saved caption lane?','CAPTION COMPANION',el('div',{},el('p',{text:'Selected '+file.name+'. The local host will verify that it belongs to this exact portable project revision. No caption is replaced unless validation succeeds.'}),el('div',{class:'modal-options'},option('Verify and replace captions','Confirm replacing only the saved caption lane.','check',()=>runCompanionImport(file,intent)),option('Cancel','Keep the current caption track.','close',closeDialog))))
}
async function runCompanionImport(file,intent){
 if(!state||busy||job||intent.visible!==revision()||intent.expected!==captionData?.revision||!cap('captionCompanion'))return
 preview.pause();captionAbort?.abort();captionSerial++;job='companion-import';controller=new AbortController();const c=controller;updateControls();saved('Verifying companion…','busy')
 const body=new FormData();body.append('revisionId',intent.visible);body.append('captionRevision',intent.expected);body.append('file',file,file.name)
 progressDialog('Verify caption companion','Checking the exact portable revision binding and replacing only the saved caption track if verification succeeds.',c)
 try{
  const result=await call('captions/companion/import',{method:'POST',body,signal:c.signal})
  acceptCaptionData(result,intent.visible);controller=null;job=null;closeDialog();captionLane?.refresh();saved('Saved locally');message('Matching companion imported and saved.')
 }catch(e){
  controller=null;await refresh();$('#modalTitle').textContent=c.signal.aborted?'Companion import cancelled':'Companion not imported';$('#modalBody').replaceChildren(el('p',{text:c.signal.aborted?'Request cancelled. The saved workspace was refreshed for review.':e.message}),option('Back to captions','Review saved revision before retrying.','left',()=>{closeDialog();openCaptions()}))
 }finally{controller=null;job=null;updateControls();captionLane?.refresh()}
}
$('#captionCompanionImport').onclick=companionImportPrompt;$('#captionCompanionExport').onclick=companionExportPrompt

let audioIntent=null
function audioImportPrompt(){
 if(!state||busy||job||!cap('audioImport'))return
 audioIntent=revision()
 openDialog('Prepare standalone voiceover','LOCAL AUDIO',el('div',{},el('p',{text:'Choose one audio-only file you have permission to use. CUT makes a new local 48 kHz PCM WAV editing copy, preserving the selected original input separately.'}),el('p',{class:'notice',text:'Up to 256 MiB uploaded and up to 10 minutes of supported audio. The voiceover source is not added to the timeline automatically. Unsupported formats are refused.'}),el('p',{text:'Use the native file control below to select audio.'})))
 openPicker($('#audioPicker'))
}
$('#audioPicker').onchange=()=>{const f=$('#audioPicker').files?.[0],v=audioIntent;audioIntent=null;if(f&&v)void importAudio(f,v)}
async function importAudio(file,visible){
 if(!state||busy||job||!cap('audioImport')||visible!==revision())return
 if(file.size<1||file.size>256*1024*1024){message('Choose a non-empty audio file up to 256 MiB.',true);return}
 const previous=new Set(doc.sources.map(s=>s.assetId));stopSourceAudio();preview.pause();job='audio-import';controller=new AbortController();const c=controller;updateControls();saved('Preparing audio…','busy')
 const body=new FormData();body.append('revisionId',visible);body.append('file',file,file.name)
 progressDialog('Prepare audio editing copy','Creating and verifying a new local PCM audio source; the existing timeline remains unchanged.',c)
 try{
  const result=await call('audio/import',{method:'POST',body,signal:c.signal})
  applyState(result,active);const id=doc.sources.find(s=>!s.video&&s.audio&&!previous.has(s.assetId))?.assetId||doc.sources.find(s=>!s.video&&s.audio&&view(s.assetId)?.available&&title(s.assetId)===file.name)?.assetId
  controller=null;job=null;closeDialog();if(id)selectAsset(id);message('Verified standalone audio saved. Choose Set voiceover to place it.')
 }catch(e){
  controller=null;await refresh();$('#modalTitle').textContent=c.signal.aborted?'Audio preparation cancelled':'Audio not imported';$('#modalBody').replaceChildren(el('p',{text:c.signal.aborted?'Request cancelled. Review the refreshed local workspace.':e.message}),option('Return to workspace','No automatic retry.','check',closeDialog))
 }finally{controller=null;job=null;updateControls()}
}
const sampleCount=t=>Math.round(num(t)*48000)
function samplesInfo(n){return Number.isSafeInteger(n)&&n>=0?(n/48000).toFixed(3)+' s':'Invalid sample value'}
function voiceoverMenu(preferred=''){
 if(!state||busy||job||!cap('voiceover'))return
 stopSourceAudio();preview.pause()
 const choices=doc.sources.filter(s=>!s.video&&s.audio?.sampleRate===48000&&view(s.assetId)?.available===true)
 const current=doc.voiceover,visible=revision()
 if(!total()||!choices.length){
  openDialog('Voiceover','ONE OPTIONAL AUDIO OVERLAY',el('div',{},el('p',{text:!total()?'Add video clips before placing a voiceover.':'Prepare a standalone audio source first. CUT supports one optional verified voiceover overlay per timeline.'}),...(cap('audioImport')?[option('Prepare voiceover copy','Choose audio-only input and create a separate verified PCM source.','audio',audioImportPrompt)]:[]),...(current?[option('Remove voiceover','Clear the saved overlay, keeping its source.','close',()=>clearVoiceover(visible))]:[])));return
 }
 const select=el('select',{id:'voiceSource','aria-label':'Voiceover source'})
 for(const s of choices)select.append(el('option',{value:s.assetId,text:alias(s.assetId)+' · '+title(s.assetId)+' ('+seconds(num(s.audio.duration))+')'}))
 select.value=choices.some(s=>s.assetId===preferred)?preferred:choices.some(s=>s.assetId===current?.assetId)?current.assetId:choices[0].assetId
 let units='seconds'
 const unitSelect=el('select',{id:'voiceUnits','aria-label':'Time display units'},el('option',{value:'seconds',text:'Seconds (nearest 48 kHz sample)'}),el('option',{value:'samples',text:'Exact samples (48 kHz)'}))
 const asSamples=input=>{const n=Number(input.value);return input.value===''||!Number.isFinite(n)||n<0?NaN:units==='samples'?n:Math.round(n*48000)}
 function sampleField(label,id){
  const input=el('input',{id,type:'number',inputmode:'decimal',min:'0',step:'any'}),hint=el('span',{class:'voice-time',text:'—'}),name=el('span',{text:label+' · seconds'})
  const item={label,name,input,hint,max:0,min:0,group:el('label',{class:'field'},name,input,hint)}
  input.oninput=()=>{const n=asSamples(input);hint.textContent=Number.isSafeInteger(n)&&n>=0?n.toLocaleString()+' samples · '+samplesInfo(n):'Invalid time'}
  return item
 }
 const start=sampleField('Source In','voiceStart'),end=sampleField('Source Out','voiceEnd'),at=sampleField('Timeline start','voiceAt')
 function setSample(item,n){item.name.textContent=item.label+' · '+units;item.input.inputMode=units==='samples'?'numeric':'decimal';item.input.step=units==='samples'?'1':'any';item.input.min=String(units==='samples'?item.min:item.min/48000);item.input.max=String(units==='samples'?item.max:item.max/48000);item.input.value=Number.isSafeInteger(n)&&n>=0?String(units==='samples'?n:Number((n/48000).toFixed(6))):'';item.input.oninput()}
 unitSelect.onchange=()=>{const points=[start,end,at].map(x=>asSamples(x.input));units=unitSelect.value;[start,end,at].forEach((x,i)=>setSample(x,points[i]))}

 const gain=el('input',{id:'voiceGain',type:'number',inputmode:'decimal',min:'-60',max:'12',step:'.001'}),muted=el('input',{id:'voiceMuted',type:'checkbox'}),hint=el('p',{class:'form-hint'})
 const apply=el('button',{id:'applyVoiceover',class:'primary wide-button',type:'button',text:current?'Replace / update voiceover':'Set voiceover'})
 function populate(){
  const same=current?.assetId===select.value,count=sampleCount(source(select.value).audio.duration),base=mode==='timeline'?Math.min(plan.samples,Math.round(frame*48000/fps())):0
  const target=same?sampleCount(current.at):Math.min(base,Math.max(0,plan.samples-1))
  const inPoint=same?sampleCount(current.start):0,outPoint=same?sampleCount(current.end):Math.min(count,Math.max(1,plan.samples-target))
  start.max=Math.max(0,count-1);end.min=1;end.max=count;at.max=Math.max(0,plan.samples-1);setSample(start,inPoint);setSample(end,outPoint);setSample(at,target)
  gain.value=same?String(current.gainMilliDb/1000):'0';muted.checked=same?current.muted:false
  hint.textContent=count.toLocaleString()+' source samples · '+plan.samples.toLocaleString()+' output samples at 48 kHz. Source Out is exclusive. Review the suggested trimmed range before applying.'
 }
 select.onchange=populate;populate()
 const atPlayhead=el('button',{type:'button',class:'ghost',text:'Place at playhead'});atPlayhead.onclick=()=>setSample(at,Math.min(Math.max(0,plan.samples-1),Math.round(frame*48000/fps())))
 apply.onclick=async()=>{
  const a=asSamples(start.input),b=asSamples(end.input),t=asSamples(at.input),g=Number(gain.value),mdb=Math.round(g*1000),count=sampleCount(source(select.value)?.audio?.duration)
  if(visible!==revision()){message('Timeline changed. Review voiceover again.',true);return}
  if(!choices.some(s=>s.assetId===select.value)||![start.input,end.input,at.input,gain].every(x=>x.value!=='')||![a,b,t,mdb].every(Number.isSafeInteger)||a<0||a>=b||b>count||t<0||t+b-a>plan.samples||!Number.isFinite(g)||Math.abs(g*1000-mdb)>1e-6||mdb< -60000||mdb>12000){message('Enter valid 48 kHz sample ranges fitting the current timeline and a gain from −60 to +12 dB.',true);return}
  if(await edit('voiceover',{assetId:select.value,start:rational(a,48000),end:rational(b,48000),at:rational(t,48000),muted:muted.checked,gainMilliDb:mdb},active))closeDialog()
 }
 openDialog(current?'Edit voiceover':'Place voiceover','ONE OPTIONAL AUDIO OVERLAY',el('div',{},el('p',{text:'Place a selected standalone PCM source on a separate audio lane. '+(current?'Applying replaces the existing saved overlay; its source stays in the bin.':'The original video audio is retained and mixed with the overlay.')}),el('label',{class:'field'},'Audio source',select),el('label',{class:'field voice-unit-control'},'Time units',unitSelect),el('div',{class:'form-row voice-fields'},start.group,end.group,at.group,el('label',{class:'field'},'Voice gain · dB',gain)),el('div',{class:'audio-state'},el('label',{},muted,'Mute voiceover'),atPlayhead),hint,el('p',{class:'notice',text:'Browser preview uses approximate timing between picture and a separate audio player. Rendered output uses the exact saved 48 kHz sample plan.'}),apply,...(current?[el('button',{class:'ghost wide-button danger-button',id:'clearVoiceover',text:'Clear voiceover from timeline',type:'button'})]:[])))
 if(current)$('#clearVoiceover').onclick=()=>clearVoiceover(visible)
}
function clearVoiceover(visible){
 if(!state||busy||job||!doc.voiceover||visible!==revision())return
 openDialog('Clear voiceover?','ONE OPTIONAL AUDIO OVERLAY',el('div',{},el('p',{text:'Remove the optional overlay from the timeline. The standalone audio source and prior saved revisions remain.'}),el('div',{class:'modal-options'},option('Clear voiceover','Confirm the edit; undo restores the previous placement.','close',async()=>{if(visible===revision()&&await edit('clear-voiceover',{},active))closeDialog()}),option('Keep voiceover','Return without an edit.','check',()=>voiceoverMenu()))))
}
$('#showVoiceover').onclick=()=>voiceoverMenu();$('#setVoiceover').onclick=()=>voiceoverMenu(asset)
function highlight(full=false){
 for(const b of $$('.clip,.audio-clip')){b.classList.toggle('selected',b.dataset.clip===active);if(b.tagName==='BUTTON')b.setAttribute('aria-pressed',String(b.dataset.clip===active))}
 for(const b of $$('.asset-card')){b.classList.toggle('active',b.dataset.asset===asset);b.setAttribute('aria-pressed',String(b.dataset.asset===asset))}
 const c=clip(active),s=source(asset)
 $('#timelineSelection').textContent=c?alias(c.assetId)+' · '+title(c.assetId)+' · '+(doc.clips.findIndex(x=>x.id===c.id)+1)+' of '+doc.clips.length:'Select a clip'
 $('#sourceActions').hidden=!s||!['source','audio'].includes(mode)
 $('#insertClip').hidden=mode==='audio';$('#setVoiceover').hidden=mode!=='audio'||!cap('voiceover');$('#sourceSelected').textContent=s?(alias(asset)+' · '+title(asset)):''
 updateControls()
}
function selectClip(id,seek=true){
 const c=clip(id);if(!c)return
 stopSourceAudio();preview.pause();active=id;asset=c.assetId;mode='timeline';highlight();renderInspector()
 if(seek)preview.timeline(seg()?.outputFirstFrame||0,false)
}
function stopSourceAudio(){
 const a=$('#sourceAudio');a.pause();if(a.getAttribute('src')){a.removeAttribute('src');a.load()}$('#audioSourcePanel').hidden=true
}
function selectAsset(id){
 if(!source(id))return
 stopSourceAudio();preview.pause();asset=id;active='';mode='source';closeInspector(false);highlight();renderInspector()
 if(audioOnly(id)){
  preview.clear();mode='audio';$('#previewEmpty').hidden=true;$('#audioSourcePanel').hidden=false;$('#captionOverlay').hidden=true
  $('#monitorHeading').textContent='Audio source monitor';$('#monitorMode').textContent='MEDIA '+alias(id)
  $('#audioSourceName').textContent=title(id);$('#audioSourceDetail').textContent='Standalone '+source(id).audio.channels+'-channel '+source(id).audio.sampleRate+' Hz PCM · '+seconds(num(source(id).audio.duration))
  $('#monitorSource').textContent=alias(id)+' · '+title(id);$('#previewBadge').textContent='SOURCE AUDIO';$('#previewNote').textContent='Audio source preview · timeline unchanged'
  const p=view(id)?.previewUrl||view(id)?.url,a=$('#sourceAudio')
  if(view(id)?.available&&safeLocalPath(p,'/media/')){a.src=p;a.load();a.hidden=false}else{a.hidden=true;$('#audioSourceDetail').textContent='Original audio unavailable. Select a verified source.'}
  $('#elapsed').textContent='—';$('#duration').textContent=seconds(num(source(id).audio.duration));$('#timecode').textContent='SOURCE';$('#playhead').hidden=true
  highlight();return
 }
 preview.source(id,0)
}
$('#sourceAudio').addEventListener('error',()=>{if(mode==='audio')message('This browser could not open the local standalone audio preview.',true)})

function browserThumbnail(thumb,m){
 if(!thumb.isConnected||thumb.classList.contains('ready')||audioOnly(m.assetId))return
 const path=m.previewUrl||m.url;if(!safeLocalPath(path,'/media/'))return
 const v=el('video',{muted:'',playsinline:'',preload:'metadata','aria-hidden':'true'});v.muted=true
 const clear=()=>{v.onerror=null;v.onseeked=null;v.onloadedmetadata=null;v.removeAttribute('src');v.load();v.remove()}
 v.onloadedmetadata=()=>{if(Number.isFinite(v.duration))v.currentTime=Math.min(v.duration/2,Math.max(0,v.duration-.03))}
 v.onseeked=()=>{
  if(!thumb.querySelector('.asset-image'))try{const c=el('canvas',{'aria-hidden':'true'});c.width=256;c.height=144;const g=c.getContext('2d');g.fillStyle='#111';g.fillRect(0,0,256,144);const w=v.videoWidth,h=v.videoHeight,scale=Math.min(256/w,144/h);g.drawImage(v,(256-w*scale)/2,(144-h*scale)/2,w*scale,h*scale);c.className='asset-image';thumb.prepend(c);thumb.classList.add('ready')}catch{}
  clear()
 }
 v.onerror=()=>clear();v.src=path;thumb.prepend(v)
}
function decorateVisuals(id,visual){
 if(!state||!visual)return
 try{
  for(const thumb of $$('.asset-thumb'))if(thumb.dataset.asset===id&&!thumb.querySelector('canvas[data-visual]')){
    for(const c of thumb.querySelectorAll('.asset-image'))c.remove()
    const c=spriteThumbnail(visual);c.dataset.visual='sprite';thumb.prepend(c);thumb.classList.add('ready')
  }
  for(const b of $$('.clip')){const s=segments(plan).find(x=>x.clipId===b.dataset.clip);if(!s||s.assetId!==id||b.clientWidth<42||b.querySelector('.clip-film'))continue
   const c=filmstrip(visual,s.sourceFirstFrame,s.sourceEndFrame,b.clientWidth);b.prepend(c);b.classList.add('has-film')
  }
  for(const a of $$('.audio-clip')){const s=segments(plan).find(x=>x.clipId===a.dataset.clip);if(!s||s.assetId!==id||a.clientWidth<30||a.querySelector('.clip-waveform'))continue
   const w=waveform(visual,num(s.sourceStart),num(s.sourceEnd),a.clientWidth);if(w){a.prepend(w);a.classList.add('has-waveform')}
  }
 }catch{} // real text/source fallback remains if browser cannot draw an observation
}
const visualCache=new VisualCache(decorateVisuals)
function requestVisibleVisuals(){
 visualScheduled=0;if(!cap('visuals')||!state)return
 const scroll=$('#timelineScroll').getBoundingClientRect()
 const ids=new Set()
 for(const b of $$('.clip')){
  const box=b.getBoundingClientRect()
  if(box.right>=scroll.left&&box.left<=scroll.right){
   const c=clip(b.dataset.clip),audio=$$('.audio-clip').find(a=>a.dataset.clip===b.dataset.clip)
   if(c&&(b.clientWidth>=42&&!b.querySelector('.clip-film')||source(c.assetId)?.audio&&audio?.clientWidth>=30&&!audio.querySelector('.clip-waveform')))ids.add(c.assetId)
  }
 }
 for(const id of ids){const existing=visualCache.peek(id);if(existing)decorateVisuals(id,existing);else if(view(id)?.available)visualCache.request(id)}
}
function scheduleVisuals(){if(!visualScheduled)visualScheduled=requestAnimationFrame(requestVisibleVisuals)}
$('#timelineScroll').addEventListener('scroll',scheduleVisuals,{passive:true})
let thumbnails=null
function renderAssets(force=false){
 const signature=JSON.stringify([cap('visuals'),...media.map(m=>[m.assetId,m.title,m.previewUrl||m.url,m.available,m.prepared,m.reason])])
 if(!force&&signature===assetSignature){highlight();return}
 assetSignature=signature;thumbnails?.disconnect();const root=$('#assets');root.replaceChildren()
 const loaded=media.filter(m=>m.available).length;$('#sourceSummary').textContent=media.length?loaded+' of '+media.length+' sources available':'No source media'
 thumbnails=new IntersectionObserver(entries=>{
  for(const entry of entries)if(entry.isIntersecting){const thumb=entry.target;thumbnails.unobserve(thumb);const m=view(thumb.dataset.asset);if(!m?.available||audioOnly(m.assetId))return
   if(cap('visuals'))visualCache.request(m.assetId).then(result=>{if(thumb.isConnected){if(result)decorateVisuals(m.assetId,result);else browserThumbnail(thumb,m)}})
   else browserThumbnail(thumb,m)
  }
 },{root,rootMargin:'40px'})
 for(const m of media){
  const s=source(m.assetId),thumb=el('span',{class:'asset-thumb','data-asset':m.assetId})
  thumb.append(el('span',{class:'asset-fallback',text:m.available?(audioOnly(m.assetId)?'AUDIO SOURCE':'LOCAL MEDIA'):'Original unavailable'}),el('span',{class:'asset-alias',text:alias(m.assetId)}));if(m.available&&!audioOnly(m.assetId))thumb.append(el('span',{class:'asset-length',text:seconds(num(s?.video?.duration||s?.audio?.duration))}))
  if(m.prepared)thumb.append(el('span',{class:'asset-copy-tag',text:'COPY'}));if(audioOnly(m.assetId)){thumb.classList.add('audio-thumb');const a=el('span',{class:'audio-thumb-icon','aria-hidden':'true'});a.innerHTML=icon('audio');thumb.prepend(a)}
  const meta=el('span',{class:'asset-meta'})
  if(s?.video)meta.append(el('span',{text:s.video.width+'×'+s.video.height}),el('span',{text:Math.round(num(s.video.frameRate)||fps())+' fps'}))
  else meta.append(el('span',{text:(s?.audio?.sampleRate||48000)/1000+' kHz'}),el('span',{text:s?.audio?.channels===1?'Mono':'Stereo'}),el('span',{text:seconds(num(s?.audio?.duration))}))
  const card=el('button',{class:'asset-card',type:'button','data-asset':m.assetId,'aria-label':'Preview '+title(m.assetId)+(m.prepared?' editing copy':'')+(!m.available?', original unavailable: '+(m.reason||'missing or unsupported media'):''),title:title(m.assetId)},thumb,el('span',{class:'asset-name',text:title(m.assetId)}),meta)
  card.onclick=()=>selectAsset(m.assetId);root.append(card);thumbnails.observe(thumb)
 }
 if(!media.length){
  const card=el('div',{class:'empty-box'},'Import a local video to populate the bin.');root.append(card)
 }
 highlight()
}
function trackWidth(){return Math.round(Math.max(innerWidth<=760?236:480,($('#timelineScroll').clientWidth||600)-($('.track-heads').offsetWidth||113))*zoom)}
function position(e,s){e.style.left=(s.outputFirstFrame/Math.max(1,total())*100)+'%';e.style.width=((s.outputEndFrame-s.outputFirstFrame)/Math.max(1,total())*100)+'%'}
function renderTimeline(){
 const width=trackWidth(),canvas=$('#trackCanvas');lastTrackWidth=width;canvas.style.width=width+'px';$('#zoomLabel').textContent=zoom===1?'Fit':zoom+'×'
 const ruler=$('#ruler'),vt=$('#videoTrack'),at=$('#audioTrack');ruler.replaceChildren();vt.replaceChildren();at.replaceChildren()
 const length=total(),duration=length/fps();$('#timelineEmpty').hidden=!!length
 if(length){
  const step=[.25,.5,1,2,5,10,30,60,120,300,600].find(x=>x/duration*width>=62)||600
  for(let i=0;i<=Math.min(600,Math.ceil(duration/step));i++){
   const t=i*step;if(t>duration)break
   const major=el('div',{class:'ruler-tick major'});major.style.left=(t/duration*100)+'%';major.append(el('span',{text:step<1?t.toFixed(2)+'s':seconds(t)}));ruler.append(major)
   for(let j=1;j<4;j++){const sub=t+step*j/4;if(sub>=duration)break;const tick=el('div',{class:'ruler-tick'});tick.style.left=(sub/duration*100)+'%';ruler.append(tick)}
  }
 }
 for(const s of segments(plan)){
  const c=clip(s.clipId),count=s.outputEndFrame-s.outputFirstFrame,px=count/Math.max(1,length)*width,compact=px<130,tiny=px<54,micro=px<30,cls=(compact?' compact':'')+(tiny?' tiny':'')+(micro?' micro':'')
  const full=alias(s.assetId)+' · '+title(s.assetId)
  const b=el('button',{class:'clip'+cls,type:'button','data-clip':s.clipId,'aria-label':full+', '+count+' frames, source In '+num(s.sourceStart).toFixed(2)+' seconds',title:full,draggable:String(cap('edit'))},el('strong',{text:compact?alias(s.assetId):full}),el('small',{text:compact?count+'f':count+' f · '+num(s.sourceStart).toFixed(2)+'s IN'}))
  position(b,s);b.onclick=()=>selectClip(s.clipId)
  b.ondragstart=e=>{if(busy||job||!cap('edit')){e.preventDefault();return}dragID=s.clipId;e.dataTransfer.setData('text/plain',s.clipId);e.dataTransfer.effectAllowed='move'}
  b.ondragover=e=>{if(dragID&&dragID!==s.clipId&&clip(dragID))e.preventDefault()}
  b.ondrop=e=>{e.preventDefault();if(dragID&&dragID!==s.clipId&&clip(dragID))edit('reorder',{clipId:dragID,index:doc.clips.findIndex(x=>x.id===s.clipId)},dragID);dragID=''}
  b.ondragend=()=>dragID='';vt.append(b)
  const hasAudio=!!source(s.assetId)?.audio,muted=!!c?.muted
  const a=el('div',{class:'audio-clip'+cls+(!hasAudio||muted?' muted':''),'data-clip':s.clipId,'aria-label':!hasAudio?'No original audio':muted?'Muted original audio':dB(c?.gainMilliDb||0)+' original audio'})
  a.innerHTML=icon(muted?'mute':'audio');a.append(el('span',{text:!hasAudio?(compact?'—':'NO AUDIO'):muted?(compact?'MUTE':'MUTED'):dB(c?.gainMilliDb||0)}));position(a,s);at.append(a)
 }
 const voice=doc?.voiceover,voiceTrack=$('#voiceTrack');$('.editor').classList.toggle('has-voice',!!voice);voiceTrack.hidden=!voice;$('#voiceHead').hidden=!voice;voiceTrack.replaceChildren()
 if(voice&&plan?.samples){const a=el('button',{type:'button',class:'audio-clip voice-clip'+(voice.muted?' muted':''),'aria-label':'Edit voiceover '+title(voice.assetId)+(voice.muted?', muted':', '+dB(voice.gainMilliDb))},el('span',{text:'VO · '+title(voice.assetId)+' · '+(voice.muted?'MUTED':dB(voice.gainMilliDb))}));a.style.left=(num(voice.at)*plan.sampleRate/plan.samples*100)+'%';a.style.width=((num(voice.end)-num(voice.start))*plan.sampleRate/plan.samples*100)+'%';a.onclick=()=>voiceoverMenu(voice.assetId);voiceTrack.append(a)}

 $('#clipCount').textContent=(doc?.clips?.length||0)+' clip'+(doc?.clips?.length===1?'':'s');highlight();visualTime();scheduleVisuals()
}
function renderInspector(){
 const c=clip(active),s=seg(),target=$('#inspector')
 if(!c||!s){target.replaceChildren(el('div',{class:'empty-box',text:'Select a timeline clip to reveal editing controls.'}));closeInspector(false);return}
 const src=source(c.assetId),range=sourceRange(c,src,s),index=doc.clips.findIndex(x=>x.id===c.id),gain=c.gainMilliDb
 target.innerHTML='<div class="inspector-title"><h3>'+esc(alias(c.assetId)+' · '+title(c.assetId))+'</h3><span>CLIP '+String(index+1).padStart(2,'0')+'</span></div>'+
 '<section class="control-section"><h4>Source range</h4><div class="form-row"><label class="field">In frame<input id="trimStart" aria-describedby="trimHint" type="number" inputmode="numeric" min="0" max="'+Math.max(0,range.count-1)+'" step="1" value="'+range.start+'"></label><label class="field">Out frame<input id="trimEnd" aria-describedby="trimHint" type="number" inputmode="numeric" min="1" max="'+range.count+'" step="1" value="'+range.end+'"></label></div>'+
 '<p class="form-hint" id="trimHint">'+(range.exact?range.count+' source frames · exclusive Out · '+(s.outputEndFrame-s.outputFirstFrame)+' output frames':'This source is outside the frame-aligned editing profile.')+'</p>'+
 '<div class="button-row"><button id="setIn" class="ghost" '+(!range.exact?'data-blocked="true"':'')+'>In at playhead</button><button id="setOut" class="ghost" '+(!range.exact?'data-blocked="true"':'')+'>Out at playhead</button></div><button class="ghost wide-button" id="applyTrim" '+(!range.exact?'data-blocked="true"':'')+'>Apply trim</button></section>'+
 '<section class="control-section"><h4>Clip order</h4><div class="button-row"><button class="ghost" id="earlier" '+(index===0?'data-blocked="true"':'')+'>'+icon('left')+'Earlier</button><button class="ghost" id="later" '+(index===doc.clips.length-1?'data-blocked="true"':'')+'>Later'+icon('right')+'</button></div></section>'+
 '<section class="control-section"><h4>Original audio</h4><div class="audio-state"><label><input id="muted" type="checkbox" '+(c.muted?'checked':'')+'>Mute clip</label><span class="tag">'+(src?.audio?'SOURCE':'NO TRACK')+'</span></div><div class="gain-row"><input id="gain" type="range" min="-12" max="6" step=".5" value="'+clamp(gain/1000,-12,6)+'" aria-label="Original audio gain in dB"><span id="gainValue" class="gain-value"></span></div><p class="form-hint">Saved gain '+dB(gain)+' · export range −12 to +6 dB.</p><button id="applyAudio" class="ghost wide-button">Apply audio</button></section>'+
 '<section class="control-section"><button id="removeClip" class="ghost wide-button danger-button" '+(!cap('remove')?'data-blocked="true"':'')+'>'+icon('trash')+'Remove clip</button><p class="form-hint">Media stays in the bin. Undo restores a removed clip.</p></section>'
 for(const b of $$('#inspector input'))b.addEventListener('focus',()=>preview.pause())
 if(!range.exact){$('#trimStart').dataset.blocked='true';$('#trimEnd').dataset.blocked='true'}
 function markPoint(which){
  if(mode!=='timeline'||seg()?.clipId!==c.id){message('Choose this clip on the timeline before marking its range.',true);return}
  const f=sourceFrameAt(c,src,s,frame,fps());if(f===null)return
  if(which==='in')$('#trimStart').value=String(f);else $('#trimEnd').value=String(f)
  $('#trimHint').textContent='Draft range · Apply trim saves this change.'
 }
 $('#setIn').onclick=()=>markPoint('in');$('#setOut').onclick=()=>markPoint('out')
 $('#applyTrim').onclick=()=>{
  const a=Number($('#trimStart').value),b=Number($('#trimEnd').value)
  if(!range.exact||!$('#trimStart').value||!$('#trimEnd').value||!Number.isInteger(a)||!Number.isInteger(b)||a<0||a>=b||b>range.count){message('Enter a valid exclusive source frame range.',true);return}
  edit('trim',{clipId:c.id,start:frameTime(a,range.rate),end:frameTime(b,range.rate)},c.id)
 }
 $('#earlier').onclick=()=>edit('reorder',{clipId:c.id,index:index-1},c.id)
 $('#later').onclick=()=>edit('reorder',{clipId:c.id,index:index+1},c.id)
 let touched=false;$('#gainValue').textContent=dB(Math.round(Number($('#gain').value)*1000));$('#gain').setAttribute('aria-valuetext',$('#gainValue').textContent)
 $('#gain').oninput=()=>{touched=true;$('#gainValue').textContent=dB(Math.round(Number($('#gain').value)*1000));$('#gain').setAttribute('aria-valuetext',$('#gainValue').textContent)}
 $('#applyAudio').onclick=()=>edit('audio',{clipId:c.id,muted:$('#muted').checked,gainMilliDb:touched?Math.round(Number($('#gain').value)*1000):gain},c.id)
 if(!src?.audio)for(const id of ['#muted','#gain','#applyAudio'])$(id).dataset.blocked='true'
 $('#removeClip').onclick=()=>edit('remove',{clipId:c.id},'')
 updateControls()
}
function applyState(data,preferred=active,{newProject=false}={}){
 const snapshot=data?.snapshot,document=data?.document||snapshot?.timeline
 if(!snapshot||!uuid(snapshot.revisionId)||!document)throw Error('Local engine returned incomplete project state.')
 const nextDoc=typeof document==='string'?JSON.parse(document):document
 if(!Array.isArray(nextDoc.clips)||!Array.isArray(nextDoc.sources))throw Error('Local engine returned an invalid edit document.')
 const different=workspace(state)!==workspace(data)||newProject
 stopSourceAudio();state={...data,document:nextDoc,plan:data.plan||null,sources:data.sources||data.media||[]};doc=nextDoc;plan=state.plan;media=state.sources;visualCache.reset(workspace(state))
 if(different||packReceipt?.revisionId!==snapshot.revisionId)packReceipt=null
 if(different){preview.clear();frame=0;zoom=1;assetSignature='';active='';asset='';closeInspector(false)}
 mode='timeline';active=clip(preferred)?preferred:doc.clips[0]?.id||''
 asset=clip(active)?.assetId||doc.sources[0]?.assetId||''
 $('#projectTitle').textContent=data.projectTitle||'Untitled project';$('#projectMenu').setAttribute('aria-label','Project '+(data.projectTitle||'Untitled project')+'. Open workspace menu')
 $('#profile').textContent=doc.width+' × '+doc.height+' / '+Math.round(fps()*100)/100+' FPS'
 $('#profileBadge').textContent=(data.imported?'IMPORTED COPY':'LOCAL')+' · '+Math.round(fps())+' FPS'
 $('#revisionLabel').textContent='REV '+String(snapshot.sequence||0).padStart(2,'0')+' · '+snapshot.revisionId.slice(-6)
 preview.setState(state)
 renderAssets(different);renderTimeline();renderInspector()
 const s=seg();if(s)preview.timeline(clamp(frame,s.outputFirstFrame,s.outputEndFrame-1),false)
 else{mode='timeline';frame=0;$('#monitorHeading').textContent='Program monitor';$('#monitorMode').textContent='SEQUENCE 01';visualTime()}
 saved('Saved locally');updateControls();void loadCaptions(different)
}
async function refresh(reason){
 try{applyState(await call('state'),active);if(reason)message(reason,true);return true}
 catch(e){saved('Host unavailable','error');message('Could not refresh local state. '+e.message,true);return false}
}
async function mutate(endpoint,body,preferred=active,newProject=false){
 if(!state||busy||job)return
 stopSourceAudio();const focused=document.activeElement,focusID=focused?.id||'',focusClip=focused?.classList?.contains('clip')?focused.dataset.clip:'';const ownerWorkspace=workspace(state)
 preview.pause();busy=true;updateControls();saved('Saving revision…','busy')
 try{
  const result=await call(endpoint,{method:'POST',body:{revisionId:revision(),...body}})
  const inserted=endpoint==='edit'&&body.action==='insert'?result.document?.clips?.[body.index]?.id:null
  applyState(result,inserted||preferred,{newProject});message(endpoint==='new'?'New project saved':endpoint==='open'?'Project opened':'Edit saved locally')
  return true
 }catch(e){
  saved('Not saved','error');if(e.status===409)await refresh(e.message+' Review refreshed state before trying again.');else message(e.message,true)
  return false
 }finally{busy=false;updateControls()
  if(!modal.open&&!newProject&&ownerWorkspace===workspace(state)&&(document.activeElement===document.body||!focused?.isConnected||document.activeElement===focused)){
   const next=focusID?document.getElementById(focusID):focusClip?$$('.clip').find(b=>b.dataset.clip===focusClip):null
   if(next&&!next.disabled&&next.getClientRects().length)next.focus({preventScroll:true})
   else if(focusClip&&active)$$('.clip').find(b=>b.dataset.clip===active)?.focus({preventScroll:true})
  }
 }
}
function edit(action,fields={},preferred=active){return mutate('edit',{action,...fields},preferred)}
$('#undo').onclick=()=>edit('undo');$('#redo').onclick=()=>edit('redo')
function split(){const c=clip(active),s=seg(),src=source(c?.assetId);if(mode!=='timeline'||!c||!s||frame<=s.outputFirstFrame||frame>=s.outputEndFrame)return;const f=sourceFrameAt(c,src,s,frame,fps());const r=src?.video?.frameRate;if(f!==null&&r)edit('split',{clipId:c.id,at:frameTime(f,r)},c.id)}
$('#split').onclick=split
$('#insertClip').onclick=()=>{if(asset&&cap('insert'))edit('insert',{assetId:asset,index:doc.clips.length},'')}
$('#play').onclick=()=>preview.toggle()
for(const b of $$('[data-transport]'))b.onclick=()=>{preview.pause();const action=b.dataset.transport,t=preview.total();if(!t)return;preview.seek(action==='start'?0:action==='end'?t-1:frame+(action==='back'?-1:1),false)}
let scrub=false
function scrubAt(e){const rect=$('#ruler').getBoundingClientRect();preview.pause();preview.timeline(Math.floor(clamp((e.clientX-rect.left)/rect.width,0,.999999)*total()),false)}
$('#ruler').addEventListener('pointerdown',e=>{if(!total()||busy||job||e.button!==0)return;scrub=true;$('#ruler').setPointerCapture(e.pointerId);e.preventDefault();scrubAt(e)})
$('#ruler').addEventListener('pointermove',e=>{if(scrub)scrubAt(e)})
for(const ev of ['pointerup','pointercancel','lostpointercapture'])$('#ruler').addEventListener(ev,()=>scrub=false)
$('#ruler').addEventListener('keydown',e=>{if(!total()||busy||job)return;if(['ArrowLeft','ArrowRight','Home','End','PageUp','PageDown'].includes(e.key)){e.preventDefault();preview.pause();preview.timeline(e.key==='Home'?0:e.key==='End'?total()-1:frame+(e.key==='ArrowLeft'?-1:e.key==='ArrowRight'?1:e.key==='PageUp'?-Math.round(fps()):Math.round(fps())),false)}})
$('#zoomOut').onclick=()=>{zoom=Math.max(1,zoom/2);renderTimeline()}
$('#zoomIn').onclick=()=>{zoom=Math.min(8,zoom*2);renderTimeline()}
new ResizeObserver(()=>{if(state&&trackWidth()!==lastTrackWidth)renderTimeline()}).observe($('#timelineScroll'))
function openInspector(){
 if(!active)return
 if(innerWidth<=760){$('.editor').classList.add('inspector-open');$('#showInspector').setAttribute('aria-expanded','true')}
 $('.inspector-panel').scrollIntoView({block:'nearest',behavior:matchMedia('(prefers-reduced-motion: reduce)').matches?'auto':'smooth'});$('#inspector').focus({preventScroll:true})
}
function closeInspector(restore=true){
 const open=$('.editor').classList.contains('inspector-open');$('.editor').classList.remove('inspector-open');$('#showInspector').setAttribute('aria-expanded','false')
 if(open&&restore&&innerWidth<=760){$('#showInspector').scrollIntoView({block:'nearest'});$('#showInspector').focus({preventScroll:true})}
}
$('#showInspector').onclick=openInspector;$('#closeInspector').onclick=()=>closeInspector(true)
for(const a of $$('[data-skip]'))a.onclick=e=>{e.preventDefault();const target=document.getElementById(a.dataset.skip);target.scrollIntoView({block:'start'});target.focus({preventScroll:true})}
function clipPicker(){
 if(!doc?.clips?.length)return
 const input=el('input',{type:'search',placeholder:'Find source or clip number','aria-label':'Find timeline clip',maxlength:'120'}),list=el('div',{class:'clip-picker-list'}),pages=el('div',{class:'button-row'})
 let offset=0
 function render(){
  const query=input.value.toLowerCase(),items=doc.clips.map((c,i)=>({c,i,s:segments(plan).find(s=>s.clipId===c.id)})).filter(x=>(String(x.i+1)+' '+alias(x.c.assetId)+' '+title(x.c.assetId)).toLowerCase().includes(query))
  list.replaceChildren()
  for(const {c,i,s} of items.slice(offset,offset+60)){
   const row=el('button',{class:'ghost project-row',type:'button','aria-label':'Select clip '+(i+1)+' '+title(c.assetId)},el('span',{},el('strong',{text:String(i+1).padStart(2,'0')+' · '+title(c.assetId)}),el('small',{text:(s?s.outputEndFrame-s.outputFirstFrame:0)+' frames · source '+alias(c.assetId)})),el('span',{text:c.id===active?'Selected':'Choose'}))
   row.onclick=()=>{closeDialog();selectClip(c.id);const b=$$('.clip').find(x=>x.dataset.clip===c.id);if(innerWidth>760)b?.focus({preventScroll:true})};list.append(row)
  }
  if(!items.length)list.append(el('p',{text:'No matching clips.'}))
  pages.replaceChildren();if(items.length>60){const prev=el('button',{class:'ghost',type:'button',text:'Previous page'}),next=el('button',{class:'ghost',type:'button',text:'Next page'});prev.disabled=offset===0;next.disabled=offset+60>=items.length;prev.onclick=()=>{offset=Math.max(0,offset-60);render()};next.onclick=()=>{offset+=60;render()};pages.append(prev,next)}
 }
 input.oninput=()=>{offset=0;render()}
 openDialog('Choose timeline clip','SEQUENCE',el('div',{},el('label',{class:'field'},'Search clips',input),list,pages));render();input.focus()
}
$('#clipList').onclick=clipPicker
function openDialog(title,kicker,body){
 const open=modal.open;if(!open)returnFocus=document.activeElement
 for(const i of $$('.picker-control'))i.hidden=true
 $('#modalTitle').textContent=title;$('#modalKicker').textContent=kicker;$('#modalBody').replaceChildren(body)
 if(!open)modal.showModal();else $('#closeModal').focus()
}
function closeDialog(){if(controller){controller.abort();return}if(modal.open)modal.close()}
$('#closeModal').onclick=closeDialog;modal.addEventListener('cancel',e=>{e.preventDefault();closeDialog()})
modal.addEventListener('close',()=>{const target=returnFocus;returnFocus=null;requestAnimationFrame(()=>{if(target?.isConnected&&!target.disabled)target.focus?.({preventScroll:true})})})
function openPicker(input){
 // Use an actual visible native file input. Mode selection is separate
 // from the OS picker, so trusted keyboard/touch activation can never
 // race a synthetic click or modal focus restoration.
 input.value=''
 if(!modal.open){openDialog('Select a local file','LOCAL WORKSPACE',el('p',{text:'Use the standard file control to select one local file.'}))}
 input.hidden=false;input.focus({preventScroll:true});input.scrollIntoView({block:'nearest'})
}
for(const i of $$('.picker-control')){i.addEventListener('change',()=>i.hidden=true);i.addEventListener('cancel',()=>{i.hidden=false;i.value=''})}
function option(label,detail,ico,handler){
 const contents=el('span',{},el('strong',{text:label}),el('small',{text:detail}))
 const b=el(handler?'button':'div',{class:'option'+(handler?' action':''),...(handler?{type:'button'}:{role:'group','aria-disabled':'true'})})
 b.innerHTML=icon(ico);b.append(contents);if(handler)b.onclick=handler;return b
}
async function download(kind='document'){
 if(!state||busy||job)return
 const visible=revision();preview.pause();job='download';updateControls()
 try{
  const blob=await attachment(kind,visible)
  saveBlob(blob,kind==='plan'?'CUT-plan.json':'CUT-timeline.cut.json')
  message('Downloaded '+kind+' · revision '+visible.slice(-6))
 }catch(e){
  if(e.status===409){const ok=await refresh();if(ok&&modal.open)closeDialog();message(ok?'Download stopped: the revision changed. Review the refreshed timeline, then choose Save or Export again.':'Download stopped: the revision changed. Reopen CUT and review it before downloading again.',true)}
  else message(e.message,true)
 }finally{job=null;updateControls()}
}
$('#save').onclick=()=>download('document')
async function projectMenu(){
 if(!state||busy||job)return
 const list=el('div',{class:'project-list'},el('p',{text:'Loading saved local projects…'}))
 const form=el('div',{class:'project-form'})
 if(cap('newProject')){
  const input=el('input',{id:'projectName',maxlength:'120',placeholder:'e.g. Weekend film','aria-label':'New project name'})
  const create=el('button',{class:'primary',type:'button',text:'New project'})
  create.onclick=async()=>{const t=input.value.trim();if(!t){input.focus();return}if(await mutate('new',{title:t},'',true))closeDialog()}
  form.append(el('label',{class:'field'},'New project title',input),create)
 }
 const body=el('div',{},el('p',{text:'Switch between saved local projects or start an empty sequence. Previous revisions remain in their original workspace.'}),form,list,
  el('div',{class:'modal-options'},...(cap('highEditor')?[option('High-profile editor','Open the separate experimental 4K / 240 FPS workspace.','folder',()=>{location.href='/highprofile/editor.html'})]:[]),option('Import media','Choose a local MP4/MOV source. Only the selected file is read.','plus',(cap('import')||cap('audioImport'))?()=>{closeDialog();chooseMedia()}:null),option('Open project package',cap('packageImport')?'Verify a selected .g6project into a separate retained local copy.':'Editable package import is not available in this local host.','folder',cap('packageImport')?packageImportPrompt:null),option('Save timeline JSON','Download the exact current revision without embedded sources.','file',()=>download('document')),...(cap('quit')?[option('Quit local editor','Stop the local CUT host. Saved project revisions remain.','close',quitPrompt)]:[])))
 openDialog('Project workspace','LOCAL WORKSPACE',body)
 try{
  const result=await call('projects'),projects=Array.isArray(result)?result:result.projects
  list.replaceChildren()
  for(const p of projects||[]){
   const slot=p.workspaceId||p.projectId,current=slot===workspace(state)
   const row=el('button',{class:'ghost project-row',type:'button','data-workspace-id':slot,text:''},el('span',{},el('strong',{text:p.title||'Untitled project'}),el('small',{text:'Revision '+String(p.revisionId||'').slice(-6)+(p.imported?' · imported copy '+slot.slice(-6):'')})),el('span',{text:current?'Current':'Open'}))
   row.disabled=current;row.onclick=async()=>{if(await mutate('open',{projectId:slot},'',true))closeDialog()}
   list.append(row)
  }
  if(!list.children.length)list.append(el('p',{text:'No other retained projects.'}))
 }catch(e){list.replaceChildren(el('p',{text:'Cannot list local projects: '+e.message}))}
}
function quitPrompt(){
 if(!state||busy||job||!cap('quit'))return
 const visible=revision()
 openDialog('Quit local CUT?','LOCAL WORKSPACE',el('div',{},el('p',{text:'Stop this local editing service. Saved projects and original media will remain in the private workspace.'}),el('div',{class:'modal-options'},
 option('Quit local editor','Confirm that the local host should stop.','close',()=>requestQuit(visible,false)),
 option('Keep working','Return to the current edit.','check',closeDialog))))
}
async function requestQuit(visible,confirmActive){
 if(!state||busy||job||!cap('quit')||visible!==revision())return
 preview.pause();busy=true;updateControls();saved('Stopping host…','busy')
 try{
  const result=await call('quit',{method:'POST',body:{revisionId:visible,...(confirmActive?{confirmActive:true}:{})}})
  if(result.ok!==true)throw Error('The local host did not confirm it stopped.')
  closeDialog();preview.clear();visualCache.reset('');state=null;doc=null;plan=null;media=[];packReceipt=null;active='';asset='';mode='timeline';frame=0;assetSignature=''
  renderAssets(true);renderTimeline();renderInspector();void loadCaptions(true);saved('Host stopped')
  $('#projectTitle').textContent='CUT is closed';$('#previewHeadline').textContent='Local editor stopped';$('#previewSub').textContent='Open CUT through the launcher to resume your saved work.';$('#emptyImport').hidden=true;message('CUT stopped. Saved projects are retained.')
 }catch(e){
  if(e.status===409&&/active/i.test(e.message)&&/confirm|running|work/i.test(e.message)&&!confirmActive){
   saved('Saved locally');openDialog('Work is still running','LOCAL WORKSPACE',el('div',{},el('p',{text:'Another local operation is active. Cancel running work and stop the host only if you want to interrupt it.'}),el('div',{class:'modal-options'},
   option('Cancel active work and quit','Confirm interruption of the local operation and stop CUT.','close',()=>requestQuit(visible,true)),option('Keep CUT running','Do not interrupt the current operation.','check',closeDialog))))
  }else if(e.status===409){await refresh(e.message+' Review the current revision before choosing Quit again.');closeDialog()}
  else{saved('Host status unconfirmed','error');message(e.message,true)}
 }finally{busy=false;updateControls()}
}
$('#projectMenu').onclick=projectMenu
function pickMedia(normalize=false,assumeRec709=false){
 if(!state||busy||job||!cap('import')||normalize&&!cap('normalizeImport'))return
 pickerIntent={revisionId:revision(),normalize,assumeRec709:normalize&&assumeRec709}
 const input=$('#mediaPicker')
 input.accept=normalize?'.mp4,.mov,.m4v,.webm,.mkv,.avi,.3gp,video/*':'.mp4,.mov,video/mp4,video/quicktime'
 openDialog(normalize?'Choose video for editing copy':'Choose local video','LOCAL MEDIA',el('div',{},el('p',{text:normalize?'Choose one supported video to create a separate local 720p/30fps editing copy. The original is preserved.':'Choose one supported MP4 or MOV with the original direct-edit profile.'}),el('p',{class:'notice',text:'Use the native file control below. Selecting nothing leaves the workspace unchanged.'})));openPicker(input)
}
function chooseMedia(){
 if(!state||busy||job||(!cap('import')&&!cap('audioImport')))return
 if(!cap('normalizeImport')&&!cap('audioImport')){pickMedia();return}
 const consent=el('input',{id:'assumeRec709',type:'checkbox'})
 const direct=option('Import as-is','For the supported H.264/Rec.709, square-pixel, progressive 30fps MP4/MOV profile. An unsupported source is refused.','video',()=>pickMedia())
 const prepared=option('Prepare editing copy','Create a NEW local 720p/30fps SDR H.264 / 48 kHz editing copy. Preserve the original input bytes.','file',()=>pickMedia(true,consent.checked))
 openDialog('Choose how to import','LOCAL MEDIA',el('div',{},el('p',{text:'CUT reads only the file you select. A prepared copy is an explicit local conversion, never an automatic fallback or replacement of your original.'}),el('div',{class:'modal-options'},direct,prepared,...(cap('audioImport')?[option('Prepare voiceover copy','Select one audio-only file. Make a separate local 48 kHz PCM editing copy; keep the original input.','audio',audioImportPrompt)]:[])),
 el('label',{class:'consent-row'},consent,el('span',{text:'For an editing copy only, allow Rec.709 to be assumed if the input has no declared color metadata.'})),
 el('p',{class:'notice',text:'Unsupported codecs, HDR, or sources outside the local converter profile may still be rejected. The assumption checkbox is optional and unchecked by default.'})))
}
$('#importMedia').onclick=chooseMedia;$('#emptyImport').onclick=chooseMedia
$('#mediaPicker').onchange=()=>{const file=$('#mediaPicker').files?.[0],intent=pickerIntent;pickerIntent=null;if(file&&intent)importFile(file,intent)}
function progressDialog(title,text,c){
 const cancel=el('button',{class:'ghost',type:'button',text:'Cancel'});cancel.onclick=()=>c.abort()
 openDialog(title,'LOCAL OPERATION',el('div',{},el('p',{text}),el('div',{class:'progress-row',role:'status'},el('span',{class:'spinner','aria-hidden':'true'}),el('span',{text:'Processing and verifying…'}),cancel)))
 cancel.focus()
}
async function importFile(file,intent){
 const visible=intent.revisionId
 if(!state||busy||job)return
 if(file.size<1||file.size>256*1024*1024){message('Choose a non-empty video no larger than 256 MiB.',true);return}
 if(visible!==revision()){message('The visible project changed. Select the media again.',true);return}
 preview.pause();job='import';controller=new AbortController();const c=controller;updateControls();saved('Importing media…','busy')
 const data=new FormData();data.append('revisionId',visible);if(intent.normalize){data.append('conversion','normalize');data.append('assumeRec709',String(!!intent.assumeRec709))}data.append('file',file,file.name)
 progressDialog(intent.normalize?'Prepare local editing copy':'Import local media',intent.normalize?'Creating and verifying a new 720p/30fps Rec.709 H.264 / 48 kHz editing copy. The original input is preserved separately.':'Reading only the selected file into local project storage. Supported profile: H.264 SDR Rec.709, progressive square-pixel 30 fps MP4/MOV; 48 kHz mono/stereo PCM/AAC or no audio.',c)
 try{
  const result=await call('import',{method:'POST',body:data,signal:c.signal})
  applyState(result,result?.document?.clips?.at(-1)?.id||'')
  controller=null;closeDialog();message('Media imported and saved')
 }catch(e){
  controller=null;const wasCancelled=c.signal.aborted
  await refresh();$('#modalTitle').textContent=wasCancelled?'Import request cancelled':'Import not completed'
  $('#modalBody').replaceChildren(el('p',{text:wasCancelled?'Import request cancelled. The workspace was refreshed so you can review what was committed before retrying.':e.message}),option('Return to workspace','No hidden retry was performed.','check',closeDialog))
  $('#closeModal').focus();if(!wasCancelled)message(e.message,true)
 }finally{controller=null;job=null;updateControls()}
}
const packageLimit=1<<30
let packageIntent=null,packGeneration=0
const bytesLabel=n=>Number.isFinite(n)?n>=1048576?(n/1048576).toFixed(n>=104857600?1:2)+' MiB':Math.ceil(n/1024)+' KiB':'Unknown size'
function packageImportPrompt(){
 if(!state||busy||job||!cap('packageImport'))return
 packageIntent=revision()
 openDialog('Import editable project','LOCAL PROJECT PACKAGE',el('div',{},el('p',{text:'Select a .g6project package. CUT verifies its declared contents, retains a separate local copy and will not overwrite an existing project. Missing or unsupported source media may prevent preview or render.'}),el('p',{class:'notice',text:'This is a plaintext project package. It may contain untrimmed originals, including media outside its visible edit.'}),el('p',{text:'Use the native file control below to select one .g6project (up to 1 GiB).'})))
 openPicker($('#projectPicker'))
}
$('#projectPicker').onchange=()=>{const f=$('#projectPicker').files?.[0],visible=packageIntent;packageIntent=null;if(f&&visible)importPackage(f,visible)}
async function importPackage(file,visible){
 if(!state||busy||job||!cap('packageImport')||visible!==revision())return
 if(!/\.g6project$/i.test(file.name)||file.size<1||file.size>packageLimit){message('Choose a .g6project no larger than 1 GiB.',true);return}
 preview.pause();job='package-import';controller=new AbortController();const c=controller;updateControls()
 const body=new FormData();body.append('revisionId',visible);body.append('file',file,file.name)
 progressDialog('Verify editable project','Checking the package and its original media. A distinct local project copy will be created only after successful verification.',c)
 try{
  const result=await call('package/import',{method:'POST',body,signal:c.signal})
  applyState(result,'',{newProject:true});controller=null;closeDialog();message('Verified project opened as a separate local copy')
 }catch(e){
  controller=null;await refresh();$('#modalTitle').textContent=c.signal.aborted?'Package import cancelled':'Package not imported'
  $('#modalBody').replaceChildren(el('p',{text:c.signal.aborted?'Request cancelled. The visible workspace has been refreshed; review it before retrying.':e.message}),option('Return to workspace','No hidden retry or overwrite.','check',closeDialog));$('#closeModal').focus()
 }finally{controller=null;job=null;updateControls()}
}
function packMenu(){if(!state||busy||job||!cap('packageExport'))return;previewPack(!!state.imported)}
async function previewPack(includeUnused){
 if(!state||busy||job||!cap('packageExport'))return
 const visible=revision(),serial=++packGeneration
 preview.pause();job='package-preview';updateControls()
 openDialog('Review editable project','LOCAL PROJECT PACKAGE',el('div',{},el('p',{text:'Preparing a list of the exact original media that could be included…'})))
 try{
  const p=await call('package/preview',{method:'POST',body:{revisionId:visible,includeUnused:!!includeUnused}})
  if(packGeneration!==serial||!modal.open)return
  if(p.revisionId!==visible||!Array.isArray(p.assets)||p.assets.length>10000||typeof p.includeUnused!=='boolean'||!Number.isSafeInteger(p.totalBytes)||p.totalBytes<0)throw Error('Invalid package preview returned by the host.')
  const list=el('div',{class:'pack-assets','aria-label':'Original media to be included'})
  let embedded=0,missing=0
  for(const a of p.assets){
   if(!a||typeof a.label!=='string'||!Number.isSafeInteger(a.bytes)||a.bytes<0||!['embedded','missing'].includes(a.storage))throw Error('Invalid media declaration in package preview.')
   if(a.storage==='embedded')embedded++;else missing++
   list.append(el('div',{class:'pack-asset'},el('span',{},el('strong',{text:a.label}),el('small',{text:(a.used?'Used in edit':'Not used in edit')+' · '+(a.storage==='embedded'?'Original bytes included':a.available?'Bytes not included':'Original unavailable')})),el('span',{class:'pack-size',text:bytesLabel(a.bytes)})))
  }
  if(!p.assets.length)list.append(el('p',{text:'No original media in this package.'}))
  const extra=el('input',{id:'includeUnused',type:'checkbox'});extra.checked=p.includeUnused;extra.disabled=!!p.imported
  extra.onchange=()=>{job=null;previewPack(extra.checked)}
  const consent=el('input',{id:'packConsent',type:'checkbox'}),pack=el('button',{id:'confirmPack',class:'primary',type:'button',text:'Pack editable project'})
  pack.disabled=true;consent.disabled=!p.canPack
  consent.onchange=()=>{pack.disabled=!consent.checked||!p.canPack}
  pack.onclick=()=>{if(consent.checked&&p.canPack)runPack(visible,p.includeUnused)}
  const details=el('div',{},el('p',{text:(p.title||'Current project')+' · '+embedded+' included original'+(embedded===1?'':'s')+' · '+missing+' missing/omitted · '+bytesLabel(p.totalBytes)}),
   el('label',{class:'consent-row'},extra,el('span',{text:p.imported?'Retain the imported selected media catalog (required for faithful repack).':'Also include unused original media. This may expose footage not in the edit.'})),list,
   el('p',{class:'notice',text:p.warning||'Editable packages contain plaintext media, including portions trimmed out of the timeline. They are not encrypted.'}),
   ...(state.captionCount?[el('p',{class:'notice',text:'Version 1 .g6project does not include captions. Save an SRT or VTT sidecar from Captions separately before moving the project.'})]:[]),
   el('label',{class:'consent-row'},consent,el('span',{text:'I have reviewed the original media list and understand the package can contain untrimmed source bytes, in plaintext.'})),
   ...(p.canPack?[]:[el('p',{class:'notice',text:'Packing is unavailable for this preview. Review missing sources or the stated package limit.'})]),pack)
  $('#modalTitle').textContent='Review original media';$('#modalBody').replaceChildren(details)
 }catch(e){
  if(e.status===409){await refresh();closeDialog();message('Packing stopped: the revision changed. Review the current edit and request a new package preview.',true)}
  else{$('#modalTitle').textContent='Package preview unavailable';$('#modalBody').replaceChildren(el('p',{text:e.message}),option('Return to export options','No package was created.','left',exportMenu))}
 }finally{job=null;updateControls()}
}
async function runPack(visible,includeUnused){
 if(!state||busy||job||!cap('packageExport')||visible!==revision())return
 preview.pause();job='package-export';controller=new AbortController();const c=controller;updateControls()
 progressDialog('Pack editable project','Writing and independently verifying the original-media package for the reviewed revision. Nothing is transferred automatically.',c)
 try{
  const r=await call('package/export',{method:'POST',body:{revisionId:visible,includeUnused:!!includeUnused,confirmed:true},signal:c.signal})
  if(r.revisionId!==visible||!uuid(r.portableRevisionId)||!safeLocalPath(r.downloadUrl,'/packages/')||!Number.isSafeInteger(r.bytes)||r.bytes<=0||!(/^[a-f0-9]{64}$/).test(r.sha256||''))throw Error('Invalid editable package receipt.')
  if(!/^[a-f0-9]{64}$/.test(r.logicalSha256||''))throw Error('The host did not confirm the portable project identity.')
  packReceipt={...r,workspaceId:workspace(state)}
  const a=el('a',{class:'option action',href:r.downloadUrl,download:'CUT-project.g6project'},el('span',{},el('strong',{text:'Download editable .g6project'}),el('small',{text:bytesLabel(r.bytes)+' · portable revision '+r.portableRevisionId.slice(-6)})))
  $('#modalTitle').textContent='Verified project package';$('#modalBody').replaceChildren(el('p',{text:'The local host completed package verification. Choose Download to save the editable plaintext project copy.'}),a,el('p',{class:'notice checksum',text:'SHA-256 '+r.sha256}),...(cap('captionCompanion')?[option('Create matching caption companion','Separately bind the current saved caption track to this exact verified project.','file',companionExportPrompt)]:[]));a.focus()
 }catch(e){
  if(!c.signal.aborted&&e.status===409)await refresh()
  $('#modalTitle').textContent=c.signal.aborted?'Package request cancelled':'Package not completed';$('#modalBody').replaceChildren(el('p',{text:c.signal.aborted?'Request cancelled. No browser download was started.':e.message}),option('Review package again','A new explicit preview and consent are required.','left',packMenu))
 }finally{controller=null;job=null;updateControls()}
}
function exportMenu(){
 const render=cap('render')&&total()>0
 openDialog('Export revision','LOCAL OUTPUT',el('div',{},el('p',{text:'Choose an output of the currently visible saved revision. Rendered video is separate from editable timeline data.'}),el('div',{class:'modal-options'},
 option('Export MP4',render?'Render and verify the selected supported project profile.':'Rendering unavailable for this workspace or empty sequence.','video',render?exportCaptionChoice:null),
 option('Editable timeline JSON','Save exact source references, ranges and audio settings. Media is not included.','file',()=>download('document')),
 option('Export decision plan',total()?'Save exact output frame and sample mapping.':'Add a clip before building a decision plan.','download',total()?()=>download('plan'):null),
 option('Pack editable project',cap('packageExport')?'Review exactly which original media bytes will be included before packing.':'Portable package export is unavailable in this local host.','folder',cap('packageExport')?packMenu:null)),
 el('p',{class:'notice',text:'The local renderer only accepts its supported media and edit profile. Unsupported files or edits are rejected rather than silently changed.'})))
}
$('#export').onclick=exportMenu
$('#suiteGuide').onclick=()=>{
 openDialog('Project handoff','GEMINERT6 SUITE',el('div',{},el('p',{text:'One project, separate tools. CUT does not detect, install, launch or contact another application.'}),el('div',{class:'modal-options'},
 option('NEXUS · Organise','A compatible .g6project manifest can be indexed as a creative project reference in NEXUS. Open NEXUS and select the package yourself.','orbit',null),
 option('OfflineBridge · Carry a copy','After saving a file, open OfflineBridge yourself and select it using Send. Pairing and permissions stay in OfflineBridge.','bridge',null),
 option('Pack editable project',cap('packageExport')?'Review and create a verified local .g6project for explicit handoff.':'The local package adapter is not available.','folder',cap('packageExport')?packMenu:null),
 option('Save timeline JSON','Download the exact visible edit document. This is not a full editable project package.','file',state?()=>download('document'):null),
 option('Export output','Choose the current local render or decision plan.','download',state?exportMenu:null)),
 el('p',{class:'notice',text:'These guide rows do not perform app launches or transfers. Packages and rendered files can be handed off explicitly; they are not sent automatically.'})))
}
function exportCaptionChoice(){
 if(!state?.captionCount){runExport();return}
 const visible=revision(),expected=state.captionRevision
 openDialog('Choose caption output','LOCAL OUTPUT',el('div',{},el('p',{text:'This revision has '+state.captionCount+' saved plain-text captions. Choose explicitly how they should be handled.'}),el('div',{class:'modal-options'},
  option('Include selectable MP4 captions',cap('captionMux')?'The local host will verify the selectable text and exact timing without changing rendered picture or audio.':'The local selectable-caption encoder is unavailable.','video',cap('captionMux')?()=>runExport('soft',visible,expected):null),
  option('Export video without captions','Explicitly omit the caption track from this MP4. Saved captions stay in your local project; export SRT or VTT separately.','download',()=>runExport('omit',visible,expected)),
  option('Back to export choices','No render has started.','left',exportMenu))))
}
async function runExport(captionMode=null,pinned=revision(),captionRevision=state?.captionRevision){
 if(!state||!cap('render')||!total()||busy||job)return
 if(pinned!==revision()||captionMode&&captionRevision!==state.captionRevision){message('The visible revision changed. Review export options again.',true);return}
 const visible=pinned;preview.pause();job='export';controller=new AbortController();const c=controller;updateControls()
 progressDialog('Rendering revision','The local host will render the selected revision and verify the result before offering a download.',c)
 try{
  const r=await call('export',{method:'POST',body:{revisionId:visible,...(captionMode?{captionRevision,captionMode}:{})},signal:c.signal})
  if(r.revisionId!==visible||captionMode&&(r.captionRevision!==captionRevision||r.captionMode!==captionMode)||!safeLocalPath(r.downloadUrl,'/exports/')||!Number.isSafeInteger(r.bytes)||r.bytes<=0||typeof r.sha256!=='string'||!(/^[a-f0-9]{64}$/).test(r.sha256))throw Error('Invalid export receipt from the local host.')
  const link=el('a',{class:'option action',href:r.downloadUrl,download:'CUT-export.mp4'},el('span',{},el('strong',{text:'Download verified MP4'}),el('small',{text:(r.bytes/1048576).toFixed(2)+' MiB · revision '+visible.slice(-6)})))
  $('#modalTitle').textContent='Verified export';$('#modalBody').replaceChildren(el('p',{text:'The local host completed its render and verification checks for the selected saved revision.'+(captionMode==='soft'?' Selectable captions are included.':captionMode==='omit'?' Captions were explicitly omitted from this MP4.':'')}),link,el('p',{class:'notice checksum',text:'SHA-256 '+r.sha256}));link.focus();message('Render verified. Ready to download.')
 }catch(e){
  if(!c.signal.aborted&&e.status===409)await refresh()
  $('#modalTitle').textContent=c.signal.aborted?'Export cancelled':'Export not completed';$('#modalBody').replaceChildren(el('p',{text:c.signal.aborted?'Render request cancelled. No download was started. Review saved state before retrying.':e.message}),option('Back to export options','The timeline remains available.','left',exportMenu));$('#closeModal').focus();if(!c.signal.aborted)message(e.message,true)
 }finally{controller=null;job=null;updateControls()}
}
document.addEventListener('keydown',e=>{
 if(document.querySelector('dialog[open]')||e.defaultPrevented||busy||job||e.target.closest?.('#captionPanel')||e.target instanceof HTMLInputElement||e.target instanceof HTMLTextAreaElement||e.target.isContentEditable)return
 const mod=e.ctrlKey||e.metaKey,key=e.key.toLowerCase()
 if(mod&&key==='z'){e.preventDefault();edit(e.shiftKey?'redo':'undo');return}
 if(mod&&key==='s'){e.preventDefault();download('document');return}
 if(e.code==='Space'&&!(e.target instanceof HTMLButtonElement)&&!(e.target instanceof HTMLAnchorElement)){e.preventDefault();preview.toggle()}
 else if(['ArrowLeft','ArrowRight'].includes(e.key)){e.preventDefault();preview.pause();preview.seek(frame+(e.key==='ArrowLeft'?-1:1)*(e.shiftKey?Math.round(fps()):1),false)}
 else if(key==='s'&&!mod){e.preventDefault();split()}
})
const actionAvailable=id=>{const e=$(id);return !!e&&!e.disabled}
const commands=[
 ['project','Project workspace','Workspace','Create or open a retained local project.','#projectMenu',()=>projectMenu(),''],
 ['quit','Quit local editor','Workspace','Ask before stopping the local host.',null,quitPrompt,''],
 ['import','Import media','Workspace','Choose one local MP4 or MOV.','#importMedia',chooseMedia,''],
 ['save','Save timeline JSON','Workspace','Download the visible revision.','#save',()=>download('document'),'Ctrl S'],
 ['pack','Pack editable project','Workspace','Review exact original media before packaging.',null,packMenu,''],
 ['openPackage','Import editable project','Workspace','Verify a selected .g6project into a separate local copy.',null,packageImportPrompt,''],
 ['export','Export revision','Workspace','Choose a verified render or exact decision plan.','#export',exportMenu,''],
 ['plan','Export decision plan','Workspace','Download the exact visible output mapping.',null,()=>download('plan'),''],
 ['handoff','Project handoff guide','Workspace','Understand NEXUS and OfflineBridge handoff.','#suiteGuide',()=>$('#suiteGuide').click(),''],
 ['undo','Undo last edit','Edit','Restore the previous document in a new local revision.','#undo',()=>edit('undo'),'Ctrl Z'],
 ['redo','Redo last edit','Edit','Reapply the previous undone edit.','#redo',()=>edit('redo'),'Ctrl Shift Z'],
 ['split','Split selected clip','Edit','Cut the current clip at the playhead.','#split',split,'S'],
 ['trim','Apply source trim','Edit','Save selected clip In and Out frame values.','#applyTrim',()=>$('#applyTrim').click(),''],
 ['audio','Apply original audio','Edit','Save selected clip mute and gain.','#applyAudio',()=>$('#applyAudio').click(),''],
 ['insert','Add selected source to timeline','Edit','Insert a full selected source at the end.','#insertClip',()=>$('#insertClip').click(),''],
 ['remove','Remove selected clip','Edit','Remove the timeline clip; keep its original media.','#removeClip',()=>$('#removeClip').click(),''],
 ['play','Play / pause','Playback','Play or pause the current preview.','#play',()=>preview.toggle(),'Space'],
 ['stepBack','Previous frame','Playback','Move the current preview one frame backward.','[data-transport=back]',()=> $('[data-transport=back]').click(),'←'],
 ['stepForward','Next frame','Playback','Move the current preview one frame forward.','[data-transport=next]',()=> $('[data-transport=next]').click(),'→'],
 ['fit','Fit timeline','View','Reset timeline zoom to the available width.',null,()=>{zoom=1;renderTimeline()},''],
 ['clips','Find timeline clip','View','Choose any clip from a searchable list, including very short clips.','#clipList',clipPicker,''],
 ['inspect','Focus selected clip inspector','View','Move keyboard or touch focus to clip controls.',null,openInspector,''],
 ['captions','Open caption workspace','Text','Edit the current saved plain-text caption track.',null,openCaptions,''],
 ['voiceover','Edit voiceover','Audio','Set or adjust one verified standalone audio overlay.',null,voiceoverMenu,'']
]
function availableCommand(row){
 const [id,,,,selector]=row
 if(busy||job)return false
 if(selector)return actionAvailable(selector)
 if(id==='quit')return !!state&&cap('quit')
 if(id==='pack')return !!state&&cap('packageExport')
 if(id==='openPackage')return !!state&&cap('packageImport')
 if(id==='plan')return !!state&&total()>0
 if(id==='fit')return !!state&&total()>0
 if(id==='inspect')return !!active
 if(id==='captions')return !!state&&cap('captions')
 if(id==='voiceover')return !!state&&cap('voiceover')
 return false
}
deck=mountCommandDeck(document.body,{
 getContext:()=>({revisionId:revision(),active,asset,mode,frame}),
 getCommands:()=>commands.map(row=>({id:row[0],label:row[1],category:row[2],description:row[3],shortcut:row[6],enabled:availableCommand(row),disabledReason:'Unavailable for the current selection or local host state.'})),
 onCommand:id=>{const row=commands.find(r=>r[0]===id);if(row&&availableCommand(row))return row[5]();message('That command is unavailable in the current editor state.',true)},
 onError:e=>message(e?.message||'Command unavailable.',true),bindShortcut:true,title:'Command palette'
})
$('#commands').hidden=false;$('#commands').onclick=()=>deck.open()
refresh()
