"""Independent semantic cross-check of the original development demo only."""
import hashlib,html,json,pathlib,sys
p=pathlib.Path(sys.argv[1])
def sha(f):return hashlib.sha256(f.read_bytes()).hexdigest()
def millis(s):
 h,m,last=s.replace(',','.').split(':');s,ms=last.split('.')
 return (int(h)*3600+int(m)*60+int(s))*1000+int(ms)
def read_text(name,vtt):
 text=(p/name).read_text(encoding='utf-8')
 if vtt:
  assert text.startswith('WEBVTT\n\n');text=text[len('WEBVTT\n\n'):]
 result=[]
 for chunk in text.strip().split('\n\n'):
  if not chunk:continue
  lines=chunk.split('\n')
  if not vtt:assert lines.pop(0).isdigit()
  a,b=lines.pop(0).split(' --> ');text='\n'.join(lines)
  result.append(dict(startMs=millis(a),endMs=millis(b),text=html.unescape(text) if vtt else text))
 return result
receipt=json.loads((p/'RECEIPT.json').read_bytes());companion=json.loads((p/'lantern.g6caption.json').read_bytes());track=json.loads((p/'lantern.json').read_bytes())
assert track==companion['track'];assert track['cues']==read_text('lantern.srt',False)==read_text('lantern.vtt',True)
assert sha(p/'lantern.json')==companion['trackSha256']==receipt['selected']['trackSha256']
assert sha(p/'lantern.g6caption.json')==receipt['companionSHA256']
for name,val in receipt['exportsSHA256'].items():assert sha(p/name)==val
assert companion['project']['logicalSha256']==receipt['sameLogicalRevisionWithMissingMedia']['project']['logicalSha256']
assert 'cueCount' not in receipt['notSelected']
print(f"{len(track['cues'])} original cues agree across independent JSON/SRT/VTT interpretations and receipts")
