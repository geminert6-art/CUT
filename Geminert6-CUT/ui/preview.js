import {num,safeLocalPath,segmentAt,segments,clamp} from './editor-model.js'
// Browser picture/audio preview; the renderer/core verifies exact output.
// Only authorized same-origin /media/ paths are used, never manifest raw paths.
export class Preview{
 constructor(video,{onTime,onPlaying,onSource,onStatus,onError,voiceElement,onVoiceStatus=()=>{}}){
  this.video=video;this.onTime=onTime;this.onPlaying=onPlaying;this.onSource=onSource;this.onStatus=onStatus;this.onError=onError
  this.state=null;this.mode='timeline';this.frame=0;this.asset=null;this.clip=null;this.playing=false;this.target=null;this.primeTarget=null;this.src='';this.raf=0;this.context=null;this.gain=null;this.voice=voiceElement;this.voiceGain=null;this.voiceSrc='';this.voicePending=false;this.onVoiceStatus=onVoiceStatus
  video.addEventListener('loadedmetadata',()=>{const t=this.target;if(t&&new URL(t.path,location.href).href===video.currentSrc)this.loadTarget(t)})
  video.addEventListener('seeked',()=>{if(this.primeTarget===this.target&&this.primeTarget){this.finishPrime(this.primeTarget);return}if(this.target&&video.readyState>=2)this.onStatus('ready')})
  video.addEventListener('loadeddata',()=>{if(this.target&&!this.primeTarget&&video.readyState>=2&&!video.seeking)this.onStatus('ready')})
  video.addEventListener('ended',()=>{if(this.playing)this.advance()})
  this.voice?.addEventListener('loadedmetadata',()=>this.syncVoice(this.frame,this.playing&&!this.video.paused,true))
  this.voice?.addEventListener('error',()=>{this.voice.pause();this.onVoiceStatus('unavailable')})
  video.addEventListener('error',()=>{if(this.src){this.pause();this.onStatus('unavailable');this.onError('This browser cannot decode the local preview. The editor has not altered the original.') }})
 }
 fps(){return num(this.state?.plan?.frameRate||this.state?.document?.frameRate)||30}
 timelineTotal(){return Number(this.state?.plan?.frames)||0}
 getSource(id){return this.state?.document?.sources?.find(s=>s.assetId===id)}
 getMedia(id){return (this.state?.sources||[]).find(s=>s.assetId===id)}
 getClip(id){return this.state?.document?.clips?.find(c=>c.id===id)}
 total(){const s=this.getSource(this.asset);return this.mode==='source'?Math.round(num(s?.video?.duration)*this.fps()):this.timelineTotal()}
 resetMedia(){this.target=null;this.primeTarget=null;this.src='';this.video.removeAttribute('src');this.video.load();this.resetVoice()}
 resetVoice(){if(!this.voice)return;this.voice.pause();this.voiceSrc='';this.voice.removeAttribute('src');this.voice.load()}
 clear(){this.pause();this.resetMedia();this.onStatus('empty')}
 setState(s){this.pause();this.resetVoice();this.state=s;this.mode='timeline';this.asset=null;this.clip=null;this.frame=clamp(this.frame,0,Math.max(0,this.timelineTotal()-1));if(!this.timelineTotal())this.clear()}
 setAudio(clip){
  const gain=clip?.muted?0:Math.pow(10,(clip?.gainMilliDb||0)/20000)
  if(this.gain){this.video.muted=false;this.video.volume=1;this.gain.gain.value=gain}
  else{this.video.muted=!!clip?.muted;this.video.volume=Math.min(1,gain)}
 }
 async audioReady(){
  if(!this.context&&window.AudioContext){try{this.context=new AudioContext();const source=this.context.createMediaElementSource(this.video);this.gain=this.context.createGain();source.connect(this.gain).connect(this.context.destination)}catch{}}
  if(this.context?.state==='suspended')await this.context.resume().catch(()=>{})
 }
 pause(){this.playing=false;this.video.pause();this.voice?.pause();cancelAnimationFrame(this.raf);this.raf=0;this.onPlaying(false)}
 async toggle(){if(this.playing){this.pause();return}if(!this.total())return;await this.audioReady();this.playing=true;this.onPlaying(true);if(this.frame>=this.total()-1)this.frame=0;this.seek(this.frame,true)}
 timeline(frame,resume=false){this.mode='timeline';return this.seek(frame,resume)}
 source(asset,frame=0){this.pause();this.mode='source';this.asset=asset;this.clip=null;return this.seek(frame,false)}
 seek(wanted,resume=this.playing){
  const max=this.total()
  if(!max){this.clear();this.onTime(0,0,this.mode,null);return}
  this.voice?.pause();this.frame=clamp(Math.round(wanted),0,max-1)
  const seg=this.mode==='timeline'?segmentAt(this.state.plan,this.frame):null
  if(this.mode==='timeline'&&!seg){this.clear();return}
  const asset=seg?.assetId||this.asset,clip=seg?this.getClip(seg.clipId):null
  this.asset=asset;this.clip=clip?.id||null
  this.onTime(this.frame,max,this.mode,this.clip);this.onSource(asset,seg,this.mode)
  const m=this.getMedia(asset),path=m?.previewUrl||m?.url
  if(!m?.available||!safeLocalPath(path,'/media/')){this.pause();this.resetMedia();this.onStatus('unavailable');return}
  this.syncVoice(this.frame,false,true)
  const sec=seg?num(seg.sourceStart)+(this.frame-seg.outputFirstFrame)/this.fps():this.frame/this.fps()
  const target={path,sec,resume,seg,prime:false};this.primeTarget=null;this.target=target;this.setAudio(clip)
  if(this.src!==path||!this.video.getAttribute('src')||this.video.error){this.video.pause();target.prime=!resume&&sec<.000001;this.src=path;this.onStatus('loading');this.video.src=path;this.video.load()}
  else if(this.video.readyState>=1)this.loadTarget(target)
 }
 syncVoice(frame,resume=false,force=false){
  const audio=this.voice,plan=this.state?.plan,s=plan?.voiceover
  if(!audio)return
  if(this.mode!=='timeline'||!s){if(this.voiceSrc)this.resetVoice();this.onVoiceStatus(this.state?.document?.voiceover?.muted?'muted':'none');return}
  const m=this.getMedia(s.assetId),path=m?.previewUrl||m?.url,rate=plan?.sampleRate
  if(!m?.available||this.getSource(s.assetId)?.video||!safeLocalPath(path,'/media/')||rate!==48000){if(this.voiceSrc)this.resetVoice();this.onVoiceStatus('unavailable');return}
  const sample=Math.round(frame*rate/this.fps()),inside=sample>=s.outputStartSample&&sample<s.outputEndSample
  this.onVoiceStatus('approximate')
  if(!inside){audio.pause();return}
  const time=(s.sourceStartSample+sample-s.outputStartSample)/rate,gain=Math.pow(10,s.gainMilliDb/20000)
  if(this.voiceGain){audio.muted=false;audio.volume=1;this.voiceGain.gain.value=gain}else{audio.volume=Math.min(1,gain);audio.muted=false}
  if(this.voiceSrc!==path||!audio.getAttribute('src')){audio.pause();this.voiceSrc=path;audio.src=path;audio.load();return}
  if(audio.error){this.onVoiceStatus('unavailable');return}
  if(audio.readyState>=1){
   if((force||Math.abs(audio.currentTime-time)>.16)&&Math.abs(audio.currentTime-time)>.002)try{audio.currentTime=time}catch{}
   if(resume&&this.playing&&!this.video.paused&&audio.paused&&!this.voicePending){
    this.voicePending=true;const src=this.voiceSrc
    audio.play().then(()=>{if(!this.playing||this.mode!=='timeline'||this.voiceSrc!==src||this.video.paused)audio.pause()}).catch(()=>this.onVoiceStatus('unavailable')).finally(()=>{this.voicePending=false})
   }
  }
  if(!resume)audio.pause()
 }
 finishPrime(t){
  if(this.target!==t||this.primeTarget!==t)return
  this.primeTarget=null
  try{this.video.currentTime=t.sec;if(this.video.readyState>=2&&!this.video.seeking)this.onStatus('ready')}
  catch(e){this.onStatus('unavailable');this.onError('Browser could not seek to the selected initial frame.')}
 }
 loadTarget(t){
  if(this.target!==t)return
  try{
   // Some mobile media pipelines report HAVE_ENOUGH_DATA while a newly
   // loaded paused frame at exactly zero is still black. A bounded real
   // decoder seek, then exact return to zero, establishes the first frame.
   // Never autoplay or commit an edit; loading overlay hides the warm-up.
   if(t.prime&&Number.isFinite(this.video.duration)&&this.video.duration>0){
    t.prime=false;this.primeTarget=t;this.onStatus('loading')
    this.video.currentTime=Math.min(1/this.fps(),this.video.duration/2)
    setTimeout(()=>{if(this.primeTarget===t)this.finishPrime(t)},700)
    return
   }

   if(Math.abs(this.video.currentTime-t.sec)>.002)this.video.currentTime=t.sec
   if(this.video.readyState>=2&&!this.video.seeking)this.onStatus('ready')
   if(t.resume&&this.playing)this.video.play().then(()=>{if(this.playing&&this.target===t){this.syncVoice(this.frame,true,true);if(!this.raf)this.raf=requestAnimationFrame(()=>this.tick())}}).catch(e=>{if(this.target===t){this.pause();this.onError('Playback unavailable: '+e.message)}})
  }catch(e){this.pause();this.onStatus('unavailable');this.onError(e.message)}
 }
 advance(){
  if(this.mode==='timeline'){
   const s=segments(this.state.plan).find(x=>x.clipId===this.clip)
   if(s&&s.outputEndFrame<this.timelineTotal()){this.seek(s.outputEndFrame,true);return}
  }
  this.frame=Math.max(0,this.total()-1);this.onTime(this.frame,this.total(),this.mode,this.clip);this.pause()
 }
 tick(){
  this.raf=0;if(!this.playing||!this.target)return
  if(this.video.readyState>=2&&!this.video.seeking&&!this.video.paused){
   const s=this.target.seg,now=this.video.currentTime,end=s?num(s.sourceEnd):this.total()/this.fps()
   if(now>=end-.004){this.advance();return}
   const offset=now-(s?num(s.sourceStart):0),start=s?.outputFirstFrame||0,limit=s?s.outputEndFrame:this.total()
   this.frame=clamp(Math.floor(offset*this.fps()+.02)+start,start,limit-1);this.syncVoice(this.frame,true);this.onTime(this.frame,this.total(),this.mode,this.clip)
  }else this.voice?.pause()
  this.raf=requestAnimationFrame(()=>this.tick())
 }
}
