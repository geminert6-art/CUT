"""Reproducible development evidence for the explicitly selected caption pair."""
import argparse,hashlib,json,pathlib,subprocess
p=argparse.ArgumentParser();p.add_argument('cli',type=pathlib.Path);p.add_argument('full_project',type=pathlib.Path);p.add_argument('missing_media_project',type=pathlib.Path);p.add_argument('new_evidence',type=pathlib.Path);a=p.parse_args()
cli=str(a.cli.resolve());out=a.new_evidence.resolve();out.mkdir(mode=0o700)
def run(*args):return subprocess.check_output([cli,*map(str,args)])
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
before=sha(a.full_project)
side=out/'lantern.g6caption.json';missing=json.loads(run('inspect',a.full_project));bound=json.loads(run('bind',a.full_project,'srt',pathlib.Path(__file__).resolve().parents[1]/'fixtures'/'lantern.srt',side));same=json.loads(run('inspect',a.missing_media_project,side))
assert missing['captionState']=='not-selected' and 'cueCount' not in missing
assert bound['captionState']=='available' and bound['cueCount']==3 and bound['trackSha256']==same['trackSha256'] and same['project']['missingOriginals']==1
outputs={}
for kind in ('srt','vtt','json'):
 path=out/('lantern.'+kind);run('export',a.full_project,side,kind,path);outputs[path.name]=sha(path)
assert before==sha(a.full_project)
(out/'RECEIPT.json').write_text(json.dumps({'originalProjectByteSHA256Unchanged':before,'notSelected':missing,'selected':bound,'sameLogicalRevisionWithMissingMedia':same,'companionSHA256':sha(side),'exportsSHA256':outputs},ensure_ascii=False,sort_keys=True,indent=2)+'\n',encoding='utf-8')
print('project logical SHA',bound['project']['logicalSha256'],'lane SHA',bound['trackSha256'],'companion SHA',sha(side))
