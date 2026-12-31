// UI timeline helpers. The Go core remains the authority for every edit.
export const num=t=>t&&Number.isSafeInteger(t.numerator)&&Number.isSafeInteger(t.denominator)&&t.denominator>0?t.numerator/t.denominator:0
export const clamp=(n,a,b)=>Math.min(b,Math.max(a,n))
const gcd=(a,b)=>{a=a<0n?-a:a;b=b<0n?-b:b;while(b)[a,b]=[b,a%b];return a||1n}
export function rational(n,d){
 if(!Number.isSafeInteger(n)||!Number.isSafeInteger(d)||d<=0)throw Error('Invalid exact time')
 const a=BigInt(n),b=BigInt(d),g=gcd(a,b)
 return {numerator:Number(a/g),denominator:Number(b/g)}
}
export function frameTime(frame,rate){
 if(!Number.isSafeInteger(frame)||frame<0||!rate||!Number.isSafeInteger(rate.numerator)||!Number.isSafeInteger(rate.denominator)||rate.numerator<=0||rate.denominator<=0)throw Error('Invalid source frame')
 return rational(frame*rate.denominator,rate.numerator)
}
export function timecode(frame,rate=30){
 const f=Math.max(0,Math.round(frame)),nominal=Math.max(1,Math.round(rate)),whole=Math.floor(f/nominal),pad=n=>String(n).padStart(2,'0')
 return [Math.floor(whole/3600),Math.floor(whole/60)%60,whole%60,f%nominal].map(pad).join(':')
}
export function seconds(sec){const n=Math.max(0,Number(sec)||0);return Math.floor(n/60)+':'+String(Math.floor(n%60)).padStart(2,'0')}
export const dB=m=>((m>0?'+':'')+(m/1000).toFixed(m%100===0?1:3)+' dB')
export function segments(plan){return Array.isArray(plan?.segments)?plan.segments:[]}
export function segmentAt(plan,frame){return segments(plan).find(s=>frame>=s.outputFirstFrame&&frame<s.outputEndFrame)||segments(plan).at(-1)||null}
export function sourceRange(clip,source,segment){
 const rate=source?.video?.frameRate,fps=num(rate),duration=num(source?.video?.duration)
 if(!fps||!clip||!segment)return {exact:false,start:segment?.sourceFirstFrame||0,end:segment?.sourceEndFrame||0,count:0,rate:null}
 const start=Math.round(num(clip.start)*fps),end=Math.round(num(clip.end)*fps),count=Math.round(duration*fps)
 const exact=Number.isSafeInteger(start)&&Number.isSafeInteger(end)&&Number.isSafeInteger(count)&&Math.abs(start/fps-num(clip.start))<1e-8&&Math.abs(end/fps-num(clip.end))<1e-8
 return {exact,start,end,count,rate}
}
export function sourceFrameAt(clip,source,segment,frame,outputRate){
 const range=sourceRange(clip,source,segment)
 if(!range.exact)return null
 return clamp(Math.round((num(clip.start)+(frame-segment.outputFirstFrame)/outputRate)*num(range.rate)),range.start,range.end)
}
export function sourceAlias(index){
 const n=index+1
 return n<27?String.fromCharCode(64+n):String(n).padStart(2,'0')
}
export const safeLocalPath=(s,prefix)=>typeof s==='string'&&s.startsWith(prefix)&&!s.includes('..')&&!s.includes('\\')&&!s.includes('?')&&!s.includes('#')&&new URL(s,location.href).origin===location.origin
export const uuid=s=>typeof s==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-[1-8][a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/.test(s)
