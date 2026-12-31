"""Reproduce the ordinary edited-project handoff on original synthetic fixtures."""
import argparse, hashlib, json, pathlib, subprocess, sys, tempfile
ROOT=pathlib.Path(__file__).resolve().parents[3]
sys.path.insert(0,str(ROOT/'Geminert6-Suite-Format'/'interop'))
from reference import verify
p=argparse.ArgumentParser();p.add_argument('cli',type=pathlib.Path);p.add_argument('demo',type=pathlib.Path);p.add_argument('new_evidence',type=pathlib.Path);a=p.parse_args()
cli=str(a.cli.resolve());output=a.new_evidence.resolve();output.mkdir(mode=0o700)
def run(*args):return json.loads(subprocess.check_output([cli,*map(str,args)]))
records={}
with tempfile.TemporaryDirectory(prefix='cut-restore-demo-') as temp:
 root=pathlib.Path(temp)
 for name in ('cut-12s','cut-12s-missing-c'):
  src=a.demo/(name+'.g6project');before=run('inspect',src);assert verify(src)==before['logicalSha256']
  work=root/(name+'-work');local=run('import',src,work);assert local['revisionId']==before['revisionId']
  unchanged=root/(name+'-unchanged.g6project');run('pack',work,unchanged);assert unchanged.read_bytes()==src.read_bytes()
  edited=run('trim',work,'00000000-0000-4000-8000-000000000101','1/1','3/1')
  target=output/(name+'-edited.g6project');after=run('pack',work,target);assert verify(target)==after['logicalSha256']
  assert after['projectId']==before['projectId'] and after['revisionId']==edited['revisionId']!=before['revisionId']
  assert after['manifest']['parents']==[before['revisionId']] and after['manifest']['assets']==before['manifest']['assets']
  received=run('import',target,root/(name+'-receiver'))
  assert received['revisionId']==after['revisionId'] and received['parents']==[before['revisionId']]
  assert received['fullExportBlocked']==('missing-c' in name) and received['decoderQualificationRequired']
  records[name]={'inputLogicalSHA256':before['logicalSha256'],'unchangedByteIdentical':True,'editedProject':after,'editedPackageSHA256':hashlib.sha256(target.read_bytes()).hexdigest(),'independentPythonSHA256':verify(target),'receiverStatus':received}
(output/'RECEIPT.json').write_text(json.dumps(records,sort_keys=True,indent=2,ensure_ascii=False)+'\n',encoding='utf-8')
for name,v in records.items():print(name,v['editedPackageSHA256'],v['independentPythonSHA256'],v['receiverStatus']['fullExportBlocked'])
