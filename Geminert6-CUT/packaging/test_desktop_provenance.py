"""Read-only source provenance / disposable notice payload tests; no build/install."""
from __future__ import annotations

import importlib.util
import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock
from zipfile import ZipFile

HERE = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("cut_packaging_builder", HERE / "build_desktop.py")
BUILDER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUILDER)

class ProvenanceTests(unittest.TestCase):
    def test_actual_source_inventory_and_notice_payload(self):
        b = BUILDER
        first = b.source_inventory()
        self.assertEqual(first, b.source_inventory())
        embed = b.source_embedding(b.ROOT, "CUT")
        notices = b.font_notices(b.ROOT, embed)
        self.assertIn("captions/raster/assets/DejaVuSans.ttf", embed)
        self.assertIn("LICENSE-DejaVu-Sans-TTF.txt", notices)
        self.assertIn("LICENSE-DejaVu.txt", notices)
        for key, value in embed.items():
            self.assertEqual(first["CUT/" + key], b.sha(value))
        for key, value in notices.items():
            self.assertEqual(first["CUT/" + b.FONT_DIR + key], b.sha(value))
        with tempfile.TemporaryDirectory(prefix="cut-notice-provenance-") as td:
            out = Path(td)
            dest = out / "payload"
            dest.mkdir()
            b.copy_font_notices(dest)
            index = (dest / "THIRD-PARTY-NOTICES.txt").read_text(encoding="utf-8")
            for name, src in notices.items():
                file = dest / "licenses" / "captions" / name
                self.assertEqual(file.read_bytes(), src.read_bytes())
                self.assertIn(f"{b.sha(src)}  licenses/captions/{name}", index)
            archive = out / "notices-only-qa.zip"
            b.zip_tree(dest, archive)
            with ZipFile(archive) as z:
                self.assertIsNone(z.testzip())
                self.assertEqual({name for name in z.namelist()}, set(b.payload_manifest(dest)))
            install, uninstall = out / "install.nsh", out / "remove.nsh"
            b.nsis_lists(dest, install, uninstall)
            for name in notices:
                self.assertIn(name, install.read_text(encoding="utf-8"))
                self.assertIn(name, uninstall.read_text(encoding="utf-8"))
            self.assertIn("THIRD-PARTY-NOTICES.txt", install.read_text())
            self.assertIn("THIRD-PARTY-NOTICES.txt", uninstall.read_text())

    def test_reviewed_embeds_are_exact_and_hash_sensitive(self):
        b = BUILDER
        with tempfile.TemporaryDirectory(prefix="cut-embed-test-") as td:
            root = Path(td)/"cut"
            root.mkdir()
            suite=Path(td)/"suite"
            suite.mkdir()
            (suite/"go.mod").write_text("module suite")
            (root/"go.work").write_text("go 1.25")
            (root/"ui").mkdir()
            (root/"ui"/"index.html").write_text("synthetic catalog")
            ui = root / "uihost"
            ui.mkdir()
            for room,names in {
                "trimassets": ("index.html", "trim.css", "trim.js"),
                "effectsassets": ("index.html", "trim.css", "trim.js"),
                "linkedassets": ("index.html", "trim.css", "trim.js"),
                "styledassets": ("index.html", "trim.css", "trim.js"),
                "stoppedlab": ("index.html", "lab.css", "lab.js"),
            }.items():
                d = ui / room
                d.mkdir()
                for name in names:
                    (d / name).write_text("test asset " + room + "/" + name)
            path = ui / "room.go"
            declaration = "\n".join("//go:embed " + room + "/" + name
                                    for room, names in (
                                        ("trimassets", ("index.html", "trim.css", "trim.js")),
                                        ("effectsassets", ("index.html", "trim.css", "trim.js")),
                                        ("linkedassets", ("index.html", "trim.css", "trim.js")),
                                        ("styledassets", ("index.html", "trim.css", "trim.js")),
                                        ("stoppedlab", ("index.html", "lab.css", "lab.js")),
                                    ) for name in names)
            path.write_text("package uihost\n" + declaration)
            e = b.source_embedding(root, "CUT")
            self.assertEqual(len(e), 15)
            self.assertEqual(set(e), b.EMBED_HOUSE)
            before = {key:b.sha(p) for key,p in e.items()}
            with mock.patch.multiple(b,ROOT=root,SUITE=suite):
                before_inventory=b.source_inventory()
            p = ui / "effectsassets" / "trim.js"
            p.write_text("changed embedded UI")
            after={key:b.sha(p) for key,p in b.source_embedding(root,"CUT").items()}
            self.assertNotEqual(before,after)
            self.assertEqual([k for k in before if before[k]!=after[k]],["uihost/effectsassets/trim.js"])
            with mock.patch.multiple(b,ROOT=root,SUITE=suite):
                after_inventory=b.source_inventory()
            self.assertEqual(sorted(k for k in before_inventory if before_inventory[k]!=after_inventory[k]),
                             ["CUT/uihost/effectsassets/trim.js"])
            for invalid in (
                "//go:embed effectsassets/*.js",
                "//go:embed unreviewed.js",
                "//go:embed ../outside.js",
                "//go:embed /tmp/outside.js",
                "//go:embed effectsassets/../trimassets/index.html",
                "//go:embed",
            ):
                path.write_text("package uihost\n" + invalid)
                with self.assertRaises(RuntimeError):
                    b.source_embedding(root,"CUT")
            path.write_text("package uihost\n//go:embed effectsassets/trim.js")
            p.unlink()
            with self.assertRaisesRegex(RuntimeError,"missing"):
                b.source_embedding(root,"CUT")
            p.write_text("")
            with self.assertRaisesRegex(RuntimeError,"missing or empty"):
                b.source_embedding(root,"CUT")
            if os.name != "nt":
                p.unlink()
                p.symlink_to(ui/"trimassets"/"trim.js")
                with self.assertRaisesRegex(RuntimeError,"linked"):
                    b.source_embedding(root,"CUT")
                p.unlink()
                p.write_text("recreated")
                d=ui/"effectsassets"
                d.rename(ui/"effects-original")
                d.symlink_to(ui/"effects-original",target_is_directory=True)
                with self.assertRaisesRegex(RuntimeError,"linked"):
                    b.source_embedding(root,"CUT")
            with self.assertRaisesRegex(RuntimeError,"unreviewed"):
                b.source_embedding(root,"Suite-Format")

    def test_font_and_full_notice_identity_fail_closed(self):
        b=BUILDER
        with tempfile.TemporaryDirectory(prefix="cut-font-license-test-") as td:
            root=Path(td)
            d=root/b.FONT_DIR
            d.mkdir(parents=True)
            (d.parent/"face.go").write_text("package raster\n//go:embed assets/DejaVuSans.ttf\n")
            font="DejaVuSans.ttf"
            for n in (font,*b.FONT_NOTICES[font]):
                (d/n).write_bytes((b.ROOT/b.FONT_DIR/n).read_bytes())
            embed=b.source_embedding(root,"CUT")
            self.assertEqual(set(b.font_notices(root,embed)),set(b.FONT_NOTICES[font]))
            for name in b.FONT_NOTICES[font]:
                p=d/name
                good=p.read_bytes()
                p.write_bytes(b"wrong or incomplete notice")
                with self.assertRaisesRegex(RuntimeError,"digest"):
                    b.font_notices(root,embed)
                p.unlink()
                with self.assertRaisesRegex(RuntimeError,"missing"):
                    b.font_notices(root,embed)
                p.write_bytes(good)
            (d/font).write_bytes(b"wrong font")
            with self.assertRaisesRegex(RuntimeError,"digest"):
                b.source_embedding(root,"CUT")

if __name__=="__main__":
    unittest.main()
