// Fixed same-origin local host contract. No token or native path persists here.
import {uuid} from './editor-model.js'
export class HostError extends Error{constructor(message,status){super(message);this.status=status}}
const allowed=new Set(['state','projects','edit','new','open','import','export','quit','package/preview','package/export','package/import','captions/edit','captions/import','captions/companion/export','captions/companion/import','audio/import'])
export async function call(endpoint,{method='GET',body,signal}={}){
 if(!allowed.has(endpoint))throw Error('Unsupported local operation')
 const options={method,credentials:'same-origin',cache:'no-store',redirect:'error',signal}
 if(body instanceof FormData)options.body=body
 else if(body!==undefined){options.headers={'Content-Type':'application/json'};options.body=JSON.stringify(body)}
 const response=await fetch('./api/'+endpoint,options)
 const data=await response.json().catch(()=>null)
 if(!response.ok||!data)throw new HostError(data?.error||('Local host returned '+response.status+'. Open CUT through its local launcher.'),response.status)
 return data
}
export async function attachment(kind,revisionId,signal){
 if(!['document','plan'].includes(kind)||!uuid(revisionId))throw Error('A visible saved revision is required.')
 const response=await fetch('./api/'+kind+'?revisionId='+encodeURIComponent(revisionId),{credentials:'same-origin',cache:'no-store',redirect:'error',signal})
 if(!response.ok){const e=await response.json().catch(()=>null);throw new HostError(e?.error||'Download failed.',response.status)}
 const type=response.headers.get('content-type')?.toLowerCase()||'',disposition=response.headers.get('content-disposition')?.toLowerCase()||''
 if(!disposition.startsWith('attachment;')||!type.startsWith('application/json'))throw Error('The local host did not return the expected attachment.')
 return response.blob()
}
export function saveBlob(blob,name){
 const u=URL.createObjectURL(blob),a=document.createElement('a');a.href=u;a.download=name;document.body.append(a);a.click();a.remove();setTimeout(()=>URL.revokeObjectURL(u),10000)
}

export async function captionState(revisionId,signal){
 if(!uuid(revisionId))throw Error('A visible timeline revision is required.')
 const response=await fetch('./api/captions?revisionId='+encodeURIComponent(revisionId),{credentials:'same-origin',cache:'no-store',redirect:'error',signal})
 const data=await response.json().catch(()=>null)
 if(!response.ok||!data)throw new HostError(data?.error||'Local caption snapshot unavailable.',response.status)
 return data
}
export async function captionAttachment(revisionId,captionRevision,format,signal){
 if(!uuid(revisionId)||!(/^[a-f0-9]{64}$/).test(captionRevision)||!['srt','vtt'].includes(format))throw Error('A visible caption and timeline revision are required.')
 const query='revisionId='+encodeURIComponent(revisionId)+'&captionRevision='+captionRevision+'&format='+format
 const response=await fetch('./api/captions/export?'+query,{credentials:'same-origin',cache:'no-store',redirect:'error',signal})
 if(!response.ok){const e=await response.json().catch(()=>null);throw new HostError(e?.error||'Caption download failed.',response.status)}
 const type=response.headers.get('content-type')?.toLowerCase()||'',disposition=response.headers.get('content-disposition')?.toLowerCase()||''
 if(!disposition.startsWith('attachment;')||!type.startsWith(format==='vtt'?'text/vtt':'application/x-subrip'))throw Error('The local host did not return the expected caption attachment.')
 return response.blob()
}
