import hashlib,json,tempfile,unittest,zipfile
from pathlib import Path
from installed_trim_inventory import InventoryError,verify_install,digest

class Inventory(unittest.TestCase):
    def fixture(self,d):
        root=d/"installed";(root/"ui").mkdir(parents=True)
        source={"CUT/test.go":"a"*64}
        parts={"CUT/CUT.exe":b"MZ synthetic launcher","CUT/cutdesk.exe":b"MZ synthetic host","CUT/ui/index.html":b"<html>fixture"}
        manifest={"target":"windows-amd64","scope":"unsigned development source cross-build; target runtime not verified","source":source,"codecBinariesBundled":False,"payload":{n:{"bytes":len(v),"sha256":hashlib.sha256(v).hexdigest()}for n,v in parts.items()}}
        parts["CUT/BUILD-MANIFEST.json"]=json.dumps(manifest).encode()
        archive=d/"build.zip";installer=d/"setup.exe";installer.write_bytes(b"MZ synthetic installer")
        with zipfile.ZipFile(archive,"w") as z:
            for n,v in parts.items():z.writestr(n,v);(root/n[4:]).write_bytes(v)
        (root/"Uninstall.exe").write_bytes(b"MZ synthetic generated uninstaller")
        (root/".cut-dev-install").write_bytes(b"Geminert6 CUT development installer v1")
        return (archive,digest(archive),installer,digest(installer),root,source)
    def test_exact_inventory(self):
        with tempfile.TemporaryDirectory() as t:
            a=self.fixture(Path(t));self.assertEqual(verify_install(*a)["verifiedPayloadFiles"],3)
    def test_pins_mismatch(self):
        with tempfile.TemporaryDirectory() as t:
            a=list(self.fixture(Path(t)))
            for index in (1,3):
                bad=a.copy();bad[index]="0"*64
                with self.assertRaises(InventoryError):verify_install(*bad)
    def test_installed_tamper_or_extra(self):
        for path,content in (("cutdesk.exe",b"changed"),("CUT.exe",b"changed"),("ui/index.html",b"changed"),("BUILD-MANIFEST.json",b"{}"),("unexpected.dll",b"unexpected")):
            with tempfile.TemporaryDirectory() as t:
                a=self.fixture(Path(t));(a[4]/path).write_bytes(content)
                with self.assertRaises(InventoryError):verify_install(*a)
    def test_wrong_source_and_link(self):
        with tempfile.TemporaryDirectory() as t:
            a=list(self.fixture(Path(t)));a[-1]={"wrong":"f"*64}
            with self.assertRaises(InventoryError):verify_install(*a)
        with tempfile.TemporaryDirectory() as t:
            d=Path(t);a=self.fixture(d);p=a[4]/"CUT.exe";data=p.read_bytes()
            p.unlink();target=d/"outside.exe";target.write_bytes(data)
            try:p.symlink_to(target)
            except OSError:self.skipTest("symlink unsupported")
            with self.assertRaises(InventoryError):verify_install(*a)
    def test_duplicate_and_escape_members(self):
        for name in ("CUT/../escape.bin","cut/CUT.exe"):
            with tempfile.TemporaryDirectory() as t:
                a=list(self.fixture(Path(t)))
                with zipfile.ZipFile(a[0],"a") as z:z.writestr(name,b"bad")
                a[1]=digest(a[0])
                with self.assertRaises(InventoryError):verify_install(*a)
if __name__=="__main__":unittest.main()
