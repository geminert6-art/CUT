import test from 'node:test'
import assert from 'node:assert/strict'
import {num,rational,frameTime,timecode,segmentAt,sourceRange,sourceFrameAt,sourceAlias,uuid,safeLocalPath,dB} from './editor-model.js'
import {validateVisual,nearestCell,waveformColumns,VisualCache} from './visuals.js'
test('Exact source-frame edit algebra and nominal 30fps timecode',()=>{
 assert.deepEqual(frameTime(18,{numerator:30,denominator:1}),{numerator:3,denominator:5})
 assert.deepEqual(rational(1800,30000),{numerator:3,denominator:50})
 assert.equal(timecode(359,30),'00:00:11:29')
 assert.equal(timecode(360,30),'00:00:12:00')
 assert.throws(()=>frameTime(1.2,{numerator:30,denominator:1}))
 assert.equal(dB(123),'+0.123 dB')
 const c={start:{numerator:1,denominator:2},end:{numerator:7,denominator:2}},source={video:{frameRate:{numerator:30,denominator:1},duration:{numerator:4,denominator:1}}},s={sourceFirstFrame:15,sourceEndFrame:105,outputFirstFrame:0,outputEndFrame:90}
 assert.deepEqual(sourceRange(c,source,s),{exact:true,start:15,end:105,count:120,rate:{numerator:30,denominator:1}})
 assert.equal(sourceFrameAt(c,source,s,45,30),60)
 assert.equal(sourceRange({...c,start:{numerator:1,denominator:7}},source,s).exact,false)
 assert.equal(segmentAt({segments:[s]},89),s)
 assert.equal(sourceAlias(0),'A');assert.equal(sourceAlias(26),'27')
})
test('Only same-origin authorized media routes and canonical UUIDs',()=>{
 globalThis.location=new URL('http://127.0.0.1:6789/')
 assert.ok(safeLocalPath('/media/00000000-0000-4000-8000-000000000001','/media/'))
 for(const x of ['https://example.com/media/1','/media/../bad','/media/x?grant=1','/media/x#other','/media/\\attacker'])assert.equal(safeLocalPath(x,'/media/'),false)
 assert.ok(uuid('00000000-0000-4000-8000-000000000001'));assert.equal(uuid('bad'),false)
})
const valid={sha256:'2'.repeat(64),frames:120,fps:30,sprite:{width:240,height:68,cells:[{frame:0,x:0,y:0,width:120,height:68},{frame:119,x:120,y:0,width:120,height:68}]},waveform:{sampleRate:48000,samples:48000,decodedSamples:48000,channels:1,bins:2,min:[[-16384,4096]],max:[[16384,8192]]}}
test('Reject malformed visual observations, require real dimensions/peak bounds',()=>{
 assert.equal(validateVisual(valid),valid)
 assert.equal(nearestCell(valid.sprite.cells,118).frame,119)
 for(const mutation of [
 x=>x.sprite.cells[1].x=200,
 x=>x.sprite.cells[1].frame=0,
 x=>x.waveform.min[0][0]=-99999,
 x=>x.waveform.max[0].pop(),
 x=>x.fps=24,
 x=>x.sha256='x'
 ]){const bad=structuredClone(valid);mutation(bad);assert.throws(()=>validateVisual(bad))}
})
test('Waveform column values reflect supplied signed source peaks and actual audio bounds',()=>{
 assert.deepEqual(waveformColumns(valid.waveform,0,1,2),[[-.5,.5],[.125,.25]])
 assert.deepEqual(waveformColumns(valid.waveform,1,2,2),[[0,0],[0,0]])
 assert.deepEqual(waveformColumns(null,0,1,3),[])
})

test('Visual cache evicts settled decoded images, preserves concurrency limits and clears project grants',async()=>{
 const loaded=[]
 const cache=new VisualCache(()=>{}, {readyLimit:2,queueLimit:4,fetcher:async id=>{const v={img:{src:id},data:valid};loaded.push(v);return v}})
 cache.reset('local-project-one')
 const ids=[1,2,3].map(n=>'00000000-0000-4000-8000-00000000000'+n)
 for(const id of ids){assert.ok(await cache.request(id));await Promise.resolve()}
 assert.equal(cache.records.size,2);assert.equal(cache.peek(ids[0]),null)
 assert.equal(loaded[0].img.src,'');assert.ok(cache.peek(ids[1]));assert.ok(cache.peek(ids[2]))
 cache.reset('local-project-two')
 assert.equal(cache.records.size,0);assert.ok(loaded.every(v=>v.img.src===''))
})
