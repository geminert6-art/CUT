"""Portable negative fixtures for the fail-closed hosted installed-host gate.
No subprocesses are launched, no real browser/accounts/packages are accessed,
and downloader fixtures substitute in-memory bytes only.
"""
import hashlib
import io
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from hosted_trim_qualification import (Refusal,exact_source,standard_preflight,
                                       wheel_spec,stream_download)

class HostedTrim(unittest.TestCase):
    def source(self,root):
        f=root/"actual.go";f.write_bytes(b"synthetic reviewed source\n")
        h=hashlib.sha256(f.read_bytes()).hexdigest()
        manifest=root/"PUBLIC-SOURCE-SHA256SUMS.txt"
        manifest.write_text(h+"  actual.go\n",encoding="utf-8")
        return manifest,{"actual.go",manifest.name}
    def test_exact_manifest_and_change(self):
        with tempfile.TemporaryDirectory()as td:
            root=Path(td);m,tracked=self.source(root)
            self.assertEqual(exact_source(root,"unused-local-fixture",tracked),(hashlib.sha256(m.read_bytes()).hexdigest(),1))
            (root/"actual.go").write_text("changed")
            with self.assertRaises(Refusal):exact_source(root,"fixture",tracked)
    def test_manifest_missing_duplicate_extra_escape(self):
        for wrong in ("", "duplicate", "extra", "escape"):
            with tempfile.TemporaryDirectory()as td:
                root=Path(td);m,tracked=self.source(root);raw=m.read_text()
                if wrong=="":m.write_text("")
                elif wrong=="duplicate":m.write_text(raw+raw)
                elif wrong=="extra":m.write_text(raw+"a"*64+"  extra.go\n")
                else:m.write_text("a"*64+"  ../outside.go\n")
                with self.assertRaises(Refusal):exact_source(root,"fixture",tracked)
    def test_no_hosted_context_never_provisions(self):
        with patch.dict(os.environ,{"GITHUB_ACTIONS":"false"},clear=True):
            with self.assertRaisesRegex(Refusal,"requires a standard disposable"):standard_preflight()
    def metadata(self):
        name="greenlet-3.5.5-cp312-cp312-win_amd64.whl"
        return {"info":{"name":"greenlet","version":"3.5.5"},"urls":[{"packagetype":"bdist_wheel","yanked":False,"filename":name,"url":"https://files.pythonhosted.org/packages/fixture/"+name,"digests":{"sha256":"a"*64},"size":100}]}
    def test_one_official_compatible_wheel(self):
        self.assertTrue(wheel_spec(self.metadata(),"greenlet","3.5.5","cp312-cp312-win_amd64")[0].endswith(".whl"))
    def test_wheel_receipt_refuses_wrong_identity_host_and_yanked(self):
        for change in ("wrongVersion","foreignHost","unsafeName","yanked","unknownHash","duplicate"):
            data=self.metadata();f=data["urls"][0]
            if change=="wrongVersion":data["info"]["version"]="9"
            elif change=="foreignHost":f["url"]=f["url"].replace("files.pythonhosted.org","example.invalid")
            elif change=="unsafeName":f["filename"]="../"+f["filename"]
            elif change=="yanked":f["yanked"]=True
            elif change=="unknownHash":f["digests"]["sha256"]="not a digest"
            else:data["urls"].append(dict(f))
            with self.assertRaises(Refusal):wheel_spec(data,"greenlet","3.5.5","cp312-cp312-win_amd64")
    def test_bounded_download_digest_and_size(self):
        data=b"test-only synthetic bytes";sha=hashlib.sha256(data).hexdigest()
        for expected,limit,size,valid in ((sha,100,len(data),True),("a"*64,100,len(data),False),(sha,8,len(data),False),(sha,100,len(data)+1,False)):
            with tempfile.TemporaryDirectory()as td:
                p=Path(td)/"fixture.whl"
                with patch("hosted_trim_qualification.get_url",return_value=io.BytesIO(data)):
                    args=("https://files.pythonhosted.org/fixture",{"files.pythonhosted.org"},p,limit,expected,size)
                    if valid:
                        stream_download(*args);self.assertEqual(p.read_bytes(),data)
                    else:
                        with self.assertRaises(Refusal):stream_download(*args)
if __name__=="__main__":unittest.main()
