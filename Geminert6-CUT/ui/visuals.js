// Render genuine host-generated source observations only. Invalid, unavailable
// or absent observations fall back to a live browser thumbnail or text.
import {uuid,clamp} from './editor-model.js'
const integer=(n,a,b)=>Number.isSafeInteger(n)&&n>=a&&n<=b
export function validateVisual(raw){
 if(!raw||typeof raw.sha256!=='string'||!(/^[a-f0-9]{64}$/).test(raw.sha256)||!integer(raw.frames,1,18000)||raw.fps!==30)throw Error('Unsupported visual metadata')
 const sprite=raw.sprite
 if(!sprite||!integer(sprite.width,1,960)||!integer(sprite.height,1,408)||sprite.width*sprite.height>3e6||!Array.isArray(sprite.cells)||sprite.cells.length<1||sprite.cells.length>48)throw Error('Invalid sprite geometry')
 let last=-1
 for(const c of sprite.cells){
  if(!c||!integer(c.frame,0,raw.frames-1)||c.frame<=last||!integer(c.x,0,sprite.width-1)||!integer(c.y,0,sprite.height-1)||c.width!==120||c.height!==68||c.x+c.width>sprite.width||c.y+c.height>sprite.height)throw Error('Invalid sprite cell')
  last=c.frame
 }
 const w=raw.waveform
 if(w!==undefined&&w!==null){
  if(w.sampleRate!==48000||!integer(w.samples,1,48000*601)||!integer(w.channels,1,2)||!integer(w.bins,1,2048)||!Array.isArray(w.min)||!Array.isArray(w.max)||w.min.length!==w.channels||w.max.length!==w.channels)throw Error('Invalid waveform geometry')
  if(w.decodedSamples!==undefined&&!integer(w.decodedSamples,1,48000*601+1024))throw Error('Invalid decoded sample count')
  for(let c=0;c<w.channels;c++){
   if(!Array.isArray(w.min[c])||!Array.isArray(w.max[c])||w.min[c].length!==w.bins||w.max[c].length!==w.bins)throw Error('Invalid peak array')
   for(let j=0;j<w.bins;j++)if(!integer(w.min[c][j],-32768,32767)||!integer(w.max[c][j],-32768,32767)||w.min[c][j]>w.max[c][j])throw Error('Invalid PCM peak value')
  }
 }
 return raw
}
export function nearestCell(cells,frame){
 let best=cells[0];for(const c of cells)if(Math.abs(c.frame-frame)<Math.abs(best.frame-frame))best=c
 return best
}
export function waveformColumns(w,startSec,endSec,width){
 if(!w||!Number.isFinite(startSec)||!Number.isFinite(endSec)||endSec<=startSec||!integer(width,1,2048))return []
 const begin=startSec*w.sampleRate,end=endSec*w.sampleRate,values=[]
 for(let x=0;x<width;x++){
  const a=begin+(end-begin)*x/width,b=begin+(end-begin)*(x+1)/width
  if(b<=0||a>=w.samples){values.push([0,0]);continue}
  let lo=32767,hi=-32768
  const first=clamp(Math.floor(Math.max(0,a)/w.samples*w.bins),0,w.bins-1),last=clamp(Math.ceil(Math.min(w.samples,b)/w.samples*w.bins)-1,first,w.bins-1)
  for(let c=0;c<w.channels;c++)for(let j=first;j<=last;j++){lo=Math.min(lo,w.min[c][j]);hi=Math.max(hi,w.max[c][j])}
  values.push([lo/32768,hi/32768])
 }
 return values
}
async function boundedJSON(response){
 if(!response.ok||!response.body)throw Error('Source observations unavailable')
 const read=response.body.getReader(),chunks=[];let total=0
 try{while(true){const {done,value}=await read.read();if(done)break;total+=value.byteLength;if(total>512*1024)throw Error('Source observation limit');chunks.push(value)}}finally{await read.cancel().catch(()=>{})}
 const b=new Uint8Array(total);let p=0;for(const c of chunks){b.set(c,p);p+=c.byteLength}
 return JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(b))
}
async function retrieve(id,signal){
 const data=validateVisual(await boundedJSON(await fetch('/api/visuals/'+id,{credentials:'same-origin',cache:'no-store',redirect:'error',signal})))
 const img=new Image(),abandon=()=>{img.src=''}
 if(signal.aborted)throw new DOMException('Cancelled','AbortError')
 signal.addEventListener('abort',abandon,{once:true})
 try{img.src='/media/'+id+'/sprite';await img.decode()}finally{signal.removeEventListener('abort',abandon)}
 if(signal.aborted)throw new DOMException('Cancelled','AbortError')
 if(img.naturalWidth!==data.sprite.width||img.naturalHeight!==data.sprite.height)throw Error('Sprite dimensions do not match its receipt')
 return {data,img}
}
export class VisualCache{
 constructor(onReady,{fetcher=retrieve,readyLimit=12,queueLimit=24}={}){
  this.onReady=onReady;this.fetcher=fetcher;this.readyLimit=readyLimit;this.queueLimit=queueLimit
  this.project='';this.records=new Map();this.failures=new Map();this.queue=[];this.running=0;this.epoch=0;this.clock=0;this.abort=new AbortController()
 }
 reset(project){
  if(this.project===project)return
  this.project=project;this.epoch++;this.abort.abort();this.abort=new AbortController()
  for(const q of this.queue)q.resolve(null)
  for(const r of this.records.values())if(r.value?.img)r.value.img.src=''
  this.queue=[];this.records.clear();this.failures.clear();this.running=0
 }
 peek(id){const r=this.records.get(id);if(r){r.touched=++this.clock;return r.value||null}return null}
 trim(){
  const ready=[...this.records.entries()].filter(([,r])=>r.value).sort((a,b)=>a[1].touched-b[1].touched)
  while(ready.length>this.readyLimit){const [id,r]=ready.shift();this.records.delete(id);if(r.value?.img)r.value.img.src=''}
 }
 request(id){
  if(!uuid(id))return Promise.resolve(null)
  if(this.records.has(id)){const r=this.records.get(id);r.touched=++this.clock;return r.promise}
  const failedUntil=this.failures.get(id)||0
  if(failedUntil>Date.now()||this.queue.length>=this.queueLimit)return Promise.resolve(null)
  this.failures.delete(id)
  let resolve;const promise=new Promise(r=>resolve=r),r={promise,value:null,touched:++this.clock};this.records.set(id,r)
  this.queue.push({id,resolve,r,epoch:this.epoch});this.pump();return promise
 }
 pump(){
  while(this.running<2&&this.queue.length){
   const q=this.queue.shift(),epoch=this.epoch;this.running++
   this.fetcher(q.id,this.abort.signal).then(v=>{
    if(this.epoch===epoch){q.r.value=v;q.r.touched=++this.clock;q.resolve(v);this.onReady(q.id,v);queueMicrotask(()=>{if(this.epoch===epoch)this.trim()})}
    else q.resolve(null)
   }).catch(()=>{
    q.resolve(null)
    if(this.epoch===epoch){this.records.delete(q.id);this.failures.set(q.id,Date.now()+30000);if(this.failures.size>256)this.failures.delete(this.failures.keys().next().value)}
   }).finally(()=>{if(this.epoch===epoch){this.running--;this.pump()}})
  }
 }
}
function canvas(w,h,cls){const c=document.createElement('canvas');c.width=w;c.height=h;c.className=cls;c.setAttribute('aria-hidden','true');return c}
export function thumbnail(visual){
 const c=canvas(256,144,'asset-image'),g=c.getContext('2d'),cell=nearestCell(visual.data.sprite.cells,Math.floor(visual.data.frames/2))
 g.fillStyle='#101114';g.fillRect(0,0,c.width,c.height);g.drawImage(visual.img,cell.x,cell.y,cell.width,cell.height,0,0,c.width,c.height);return c
}
export function filmstrip(visual,startFrame,endFrame,pixels){
 const width=Math.round(clamp(pixels,30,1024)),c=canvas(width,42,'clip-film'),g=c.getContext('2d')
 const count=Math.max(1,Math.min(10,Math.ceil(width/90)))
 for(let i=0;i<count;i++){const frame=startFrame+Math.floor((endFrame-startFrame)*(i+.5)/count),cell=nearestCell(visual.data.sprite.cells,frame),x=Math.round(i*width/count),next=Math.round((i+1)*width/count);g.drawImage(visual.img,cell.x,cell.y,cell.width,cell.height,x,0,next-x,c.height)}
 return c
}
export function waveform(visual,startSec,endSec,pixels){
 const w=visual.data.waveform;if(!w)return null
 const width=Math.round(clamp(pixels,30,1024)),c=canvas(width,33,'clip-waveform'),g=c.getContext('2d'),cols=waveformColumns(w,startSec,endSec,width),mid=c.height/2
 g.clearRect(0,0,width,c.height);g.fillStyle='#8ca8b5'
 for(let x=0;x<cols.length;x++){const [lo,hi]=cols[x],top=mid-hi*mid*.88,bottom=mid-lo*mid*.88;g.fillRect(x,top,1,Math.max(0,bottom-top))}
 return c
}
