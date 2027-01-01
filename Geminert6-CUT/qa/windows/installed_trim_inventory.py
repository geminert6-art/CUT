"""Read-only exact installed-payload check against explicitly approved build files.
The generated NSIS uninstaller is not an entry in the payload manifest and is
not executed by this qualification. No signatures or release claims follow.
"""
import hashlib, json, re, stat, zipfile
from pathlib import Path

class InventoryError(Exception):pass

MAX_PACKAGE=200<<20
MAX_ENTRIES=4000
HEX=re.compile(r"[a-f0-9]{64}\Z")
SAFE=re.compile(r"[A-Za-z0-9_. /-]+\Z")
def require(value):
    if not value:raise InventoryError("reviewed installed build inventory does not match")
def digest(p):
    with p.open("rb") as f:return hashlib.file_digest(f,"sha256").hexdigest()
def ordinary(p,is_dir=False):
    try:
        a=p.lstat()
        return (stat.S_ISDIR(a.st_mode) if is_dir else stat.S_ISREG(a.st_mode)) and not (getattr(a,"st_file_attributes",0)&0x400) and (is_dir or a.st_nlink==1)
    except OSError:return False
def ancestry(p):
    # Check before descent and before execution; only ordinary local paths.
    return p.is_absolute() and all(ordinary(parent,True)for parent in p.parents)
def pinned_file(p,expected,limit=MAX_PACKAGE):
    require(HEX.fullmatch(expected) and ancestry(p) and ordinary(p) and 0<p.stat().st_size<=limit and digest(p)==expected)
def installed_files(root):
    require(ancestry(root) and ordinary(root,True));seen={};stack=[root];count=0
    while stack:
        folder=stack.pop()
        for p in folder.iterdir():
            count+=1;require(count<=MAX_ENTRIES)
            if ordinary(p,True):stack.append(p)
            else:require(ordinary(p));seen[p.relative_to(root).as_posix()]=p
    return seen
def safe_member(name):
    return bool(SAFE.fullmatch(name) and name.startswith("CUT/") and len(name)<240 and all(part not in ("",".","..") for part in name.split("/")))
def verify_install(archive,archive_sha,installer,installer_sha,installed,expected_source):
    pinned_file(archive,archive_sha);pinned_file(installer,installer_sha)
    with installer.open("rb") as f:require(f.read(2)==b"MZ")
    real=installed_files(installed)
    with zipfile.ZipFile(archive) as z:
        listing=z.infolist()
        require(1<=len(listing)<=MAX_ENTRIES and sum(x.file_size for x in listing)<=MAX_PACKAGE)
        names=[x.filename for x in listing]
        require(len(set(n.lower()for n in names))==len(names) and all(safe_member(x.filename) and not x.is_dir() and not (x.flag_bits&1) and (x.external_attr>>16)&0o170000 in (0,stat.S_IFREG) for x in listing))
        manifestname="CUT/BUILD-MANIFEST.json"
        require(manifestname in names and 1<=z.getinfo(manifestname).file_size<=4<<20)
        raw=z.read(manifestname);m=json.loads(raw)
        require(m["target"]=="windows-amd64" and m["scope"]=="unsigned development source cross-build; target runtime not verified" and m["source"]==expected_source and m["codecBinariesBundled"] is False and isinstance(m["payload"],dict))
        payload=m["payload"]
        require(set(names)==set(payload)|{manifestname} and {"CUT/CUT.exe","CUT/cutdesk.exe","CUT/ui/index.html"}<=set(payload))
        require(set(real)=={n[4:]for n in names}|{".cut-dev-install","Uninstall.exe"})
        require(real["BUILD-MANIFEST.json"].stat().st_size==len(raw) and real["BUILD-MANIFEST.json"].read_bytes()==raw)
        require(real[".cut-dev-install"].stat().st_size==len(b"Geminert6 CUT development installer v1") and real[".cut-dev-install"].read_bytes()==b"Geminert6 CUT development installer v1")
        require(0<real["Uninstall.exe"].stat().st_size<=MAX_PACKAGE)
        with real["Uninstall.exe"].open("rb") as f:require(f.read(2)==b"MZ")
        for name,meta in payload.items():
            p=real[name[4:]]
            require(set(meta)=={"bytes","sha256"} and type(meta["bytes"]) is int and 0<=meta["bytes"]<=MAX_PACKAGE and HEX.fullmatch(meta["sha256"]) and z.getinfo(name).file_size==meta["bytes"]==p.stat().st_size)
            with z.open(name) as f:archive_member_sha=hashlib.file_digest(f,"sha256").hexdigest()
            require(archive_member_sha==meta["sha256"]==digest(p))
    return {"verifiedPayloadFiles":len(payload),"buildArchiveSHA256":archive_sha,"installerSHA256":installer_sha,"hostSHA256":payload["CUT/cutdesk.exe"]["sha256"],"launcherSHA256":payload["CUT/CUT.exe"]["sha256"],"generatedUninstallerExecuted":False}
