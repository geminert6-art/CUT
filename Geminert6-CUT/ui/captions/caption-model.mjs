/** Immediate UI validation mirroring CUT captions.Track v1. The Go host is
 * still authoritative for decoding, canonicalization, persistence and export. */
export const MAX_DURATION_MS = 7_200_000;
export const MAX_CUES = 4_000;
export const MAX_CUE_TEXT = 500;
export const MAX_FILE_BYTES = 1 << 20;
export const MAX_TOTAL_TEXT = MAX_FILE_BYTES / 2;

const encoder = new TextEncoder();
export const byteLength = value => encoder.encode(value).length;
export class CaptionError extends Error {
  constructor(code, message) { super(message); this.name = "CaptionError"; this.code = code; }
}
const fail = (code, message) => { throw new CaptionError(code, message); };
export function validTime(ms, duration = MAX_DURATION_MS) {
  return Number.isSafeInteger(ms) && ms >= 0 && ms <= duration;
}
function validateDuration(ms) {
  if (!validTime(ms)) fail("duration", "The project duration is outside the supported two-hour caption profile.");
}

export function formatTime(ms) {
  if (!validTime(ms)) fail("time", "Caption times must be valid nonnegative milliseconds.");
  const pad = (n, digits = 2) => String(n).padStart(digits, "0");
  return pad(Math.floor(ms/3600000)) + ":" + pad(Math.floor(ms/60000)%60) + ":" +
    pad(Math.floor(ms/1000)%60) + "." + pad(ms%1000,3);
}
export function parseTime(value) {
  if (typeof value !== "string") fail("time", "Enter time as HH:MM:SS.mmm.");
  const match = /^(\d{2}):(\d{2}):(\d{2})\.(\d{3})$/.exec(value.trim());
  if (!match) fail("time", "Enter time as HH:MM:SS.mmm, for example 00:01:05.250.");
  const [,h,m,s,sub] = match.map(Number);
  const result = h*3600000 + m*60000 + s*1000 + sub;
  if (m>=60 || s>=60 || !validTime(result))
    fail("time", "Caption time is outside the supported range (00:00:00.000–02:00:00.000).");
  return result;
}
export function validateText(text) {
  if (typeof text !== "string" || !text.trim())
    fail("text", "Enter caption text.");
  if (byteLength(text) > MAX_CUE_TEXT)
    fail("text-size", "A caption can contain at most 500 UTF-8 bytes.");
  if (/[\p{Cs}]/u.test(text) || /[\p{Cc}]/u.test(text.replace(/[\n\t]/g,"")) ||
      text.includes("\r") || text.includes("-->"))
    fail("text", "Unsupported control characters or subtitle timing delimiter in text.");
  const lines = text.split("\n");
  if (lines.length > 4 || lines.some(line => !line.trim()))
    fail("text-lines", "Use up to four nonempty lines with no blank lines.");
  return text;
}

function canonicalCue(raw,duration) {
  if (!raw || typeof raw !== "object" || !validTime(raw.startMs,duration) ||
      !validTime(raw.endMs,duration) || raw.endMs<=raw.startMs)
    fail("bounds","A caption must start before it ends and stay within the project.");
  validateText(raw.text);
  return Object.freeze({startMs:raw.startMs,endMs:raw.endMs,text:raw.text});
}
export function validateTrack(raw,duration) {
  validateDuration(duration);
  if (!raw || raw.version!==1 || !Array.isArray(raw.cues) || raw.cues.length>MAX_CUES)
    fail("track","Unsupported caption track or too many captions.");
  let end=0, size=0;
  const cues=raw.cues.map((entry,i)=>{
    const cue=canonicalCue(entry,duration);
    if(cue.startMs<end)
      fail("overlap","Caption "+(i+1)+" overlaps another caption or is out of order.");
    size+=byteLength(cue.text); end=cue.endMs;
    if(size>MAX_TOTAL_TEXT)fail("track-size","The caption lane exceeds its total text limit.");
    return cue;
  });
  return Object.freeze({version:1,cues:Object.freeze(cues)});
}
export function sameTrack(a,b) {
  return a===b || !!a && !!b && a.version===b.version && a.cues.length===b.cues.length &&
    a.cues.every((q,i)=>q.startMs===b.cues[i].startMs&&q.endMs===b.cues[i].endMs&&q.text===b.cues[i].text);
}
export function snapshot(raw) {
  if(!raw||typeof raw.revision!=="string"||!raw.revision.trim()||
     raw.revision.length>256||/[\p{Cc}\p{Cs}]/u.test(raw.revision))
    fail("revision","The host must identify the current combined caption and project revision.");
  validateDuration(raw.durationMs);
  if(!validTime(raw.playheadMs,raw.durationMs))
    fail("playhead","The current playhead is outside this project.");
  const capabilities=Object.freeze({
    edit:raw.capabilities?.edit===true,
    import:raw.capabilities?.import===true,
    export:raw.capabilities?.export===true,
  });
  return Object.freeze({revision:raw.revision,durationMs:raw.durationMs,
    playheadMs:raw.playheadMs,capabilities,track:validateTrack(raw.track,raw.durationMs)});
}

/** Return a new validated candidate, without changing the original. Replace
 * preserves index, just like Go Track.Replace. Insert sorts by start. */
export function applyOperation(track,duration,operation) {
  const base=validateTrack(track,duration);
  if(!operation || typeof operation!=="object")fail("operation","Choose a valid caption operation.");
  const cues=base.cues.slice(); let index;
  if(operation.type==="insert") {
    const cue=canonicalCue(operation.cue,duration);
    index=cues.findIndex(x=>x.startMs>=cue.startMs);
    if(index<0)index=cues.length;
    cues.splice(index,0,cue);
  } else {
    index=operation.index;
    if(!Number.isSafeInteger(index)||index<0||index>=cues.length)
      fail("index","This caption is no longer in the lane.");
    if(operation.type==="replace")cues[index]=canonicalCue(operation.cue,duration);
    else if(operation.type==="remove")cues.splice(index,1);
    else fail("operation","Unsupported caption operation.");
  }
  return Object.freeze({track:validateTrack({version:1,cues},duration),index});
}
export function activeIndex(track,ms) {
  if(!validTime(ms))return -1;
  let lo=0,hi=track.cues.length;
  while(lo<hi){const mid=(lo+hi)>>1;if(track.cues[mid].endMs<=ms)lo=mid+1;else hi=mid;}
  return lo<track.cues.length&&track.cues[lo].startMs<=ms&&ms<track.cues[lo].endMs?lo:-1;
}
/** Do not shift any existing caption or snap the playhead to another gap. */
export function suggestAt(track,duration,playhead,preferred=2000) {
  validateDuration(duration);
  if(!validTime(playhead,duration)||playhead===duration||track.cues.length>=MAX_CUES)
    return null;
  if(activeIndex(track,playhead)!==-1)return null;
  const next=track.cues.find(q=>q.startMs>playhead);
  const step=Number.isSafeInteger(preferred)&&preferred>0?preferred:2000;
  const end=Math.min(duration,next?.startMs??duration,playhead+step);
  return end>playhead?Object.freeze({startMs:playhead,endMs:end,text:""}):null;
}
export function sidecarFormat(name,size) {
  if(typeof name!=="string"||!Number.isSafeInteger(size)||size<1||size>MAX_FILE_BYTES)
    fail("file-size","Choose a nonempty caption file no larger than 1 MiB.");
  const match=/\.(srt|vtt)$/i.exec(name);
  if(!match)fail("format","Choose a plain SRT (.srt) or WebVTT (.vtt) file.");
  return match[1].toLowerCase();
}
export function srtTextPortable(track) {
  return !track.cues.some(c=>/[<>]/.test(c.text));
}
