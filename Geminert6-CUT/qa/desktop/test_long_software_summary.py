"""Synthetic parser contract fixtures, not actual media qualification."""
import importlib.util, os, pathlib, tempfile, unittest
p=pathlib.Path(__file__).with_name("long_software_summary.py")
sp=importlib.util.spec_from_file_location("qual",p);q=importlib.util.module_from_spec(sp);sp.loader.exec_module(q)
class Proof(unittest.TestCase):
    def fixture(self):
        t=q.LONG
        lines=[
            "hour admitted exact 216000 frames / 345600000 stereo sample pairs, zero PCM staging bytes, 1382400000 repeat mix work pairs, 503316480 reserved bytes; starting real export",
            "hour phase source-verification 1/1 elapsed=2m1s","hour phase encode-clips 1/1 elapsed=5m0s","hour phase mux 1/1 elapsed=6m0s",
            "hour phase verify-presented-frames 216000/216000 elapsed=10m0s","hour phase verify-stored-frames 216000/216000 elapsed=12m0s",
            "hour phase verify-selected-audio 1/1 elapsed=13m0s","hour phase stream-encode-replay-audio 345600000/345600000 elapsed=20m0s","hour phase verify-final-av 1/1 elapsed=24m0s",
            "ACTUAL 7200 SECONDS 720p30: 216000 independently decoded frames and packets; 345600000 exact stereo presentation pairs, 0 terminal codec pad, independently decoded source and presented PCM match their respective SHA receipts; source files untouched; streamed mix, zero PCM staging; final 12345678 bytes SHA "+"1"*64+", video packet SHA "+"2"*64+", correlation [0.9999 0.9999] RMS ratio [1 1], render wall 19m30.02s, complete fixture+proof wall 25m30s",
            "hour fixture: exact 1382400044-byte sparse canonical WAV, 11609600 nonzero synthetic stereo pairs, allocated directory bytes 47000000; starting source setup",
            'hour guard: sampled physical peak 47000000 bytes, logical peak 1400000000 bytes, minimum same-volume free 1300000000 bytes, process tree RSS 170000000 bytes (max 2 descendant processes), duplicate source PCM=false mixed PCM=false, guard=""',
        ]
        return [{"Action":"start","Package":q.PACKAGE},{"Action":"run","Test":t,"Package":q.PACKAGE}]+[{"Action":"output","Test":t,"Package":q.PACKAGE,"Output":"    long_media_qualification_test.go:100: "+x+"\n"} for x in lines]+[{"Action":"pass","Test":t,"Package":q.PACKAGE},{"Action":"pass","Package":q.PACKAGE}]
    def test_fixture_shape_only(self):
        r=q.long_summary(self.fixture(),"a"*40)
        self.assertEqual(r["frames"],216000)
        self.assertEqual(r["presentedStereoPairs"],345600000)
        self.assertEqual(r["renderElapsedMs"],1170020)
        self.assertEqual(r["fixtureProofElapsedMs"],1530000)
    def test_missing_each_event_fails(self):
        for index in range(len(self.fixture())):
            e=self.fixture();e.pop(index)
            with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
    def test_skip_duplicate_foreign_failure_and_wrong_hash_rejected(self):
        for action in ["skip","pass","fail","run"]:
            e=self.fixture();e.insert(-1,{"Action":action,"Test":q.LONG,"Package":q.PACKAGE})
            with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
        e=self.fixture();e[2]["Package"]="foreign/test"
        with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
        with self.assertRaises(ValueError):q.long_summary(self.fixture(),"invalid")
    def test_malformed_marker_values_rejected(self):
        for old,new in [
            ("0 terminal codec pad","1 terminal codec pad"),("source PCM=false","source PCM=true"),
            ("1300000000","1000000"),("0.9999 0.9999","0.1 1"),("0.9999 0.9999","2.5 1"),
            ("216000/216000","216000/2160000"),("19m30.02s","lowercasetoken"),
            ("25m30s","1m0s")]:
            e=self.fixture()
            for item in e:
                if item.get("Output"):item["Output"]=item["Output"].replace(old,new)
            with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
    def test_conflicting_duplicate_markers_refused(self):
        for phrase in ("hour guard:","ACTUAL 7200","hour fixture:","hour admitted exact","hour phase mux"):
            e=self.fixture();x=next(dict(x) for x in e if phrase in x.get("Output",""))
            if phrase=="hour guard:":x["Output"]=x["Output"].replace('guard=""','guard="failure"')
            e.insert(-2,x)
            with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
    def test_reordered_terminal_phases_fail(self):
        e=self.fixture()
        e[4],e[5]=e[5],e[4]
        with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
    def test_preflight_requires_each_named_run_pass(self):
        e=[{"Action":"start","Package":q.PACKAGE}]+[{"Action":a,"Test":n,"Package":q.PACKAGE} for n in q.PRE for a in ("run","pass")]+[{"Action":"pass","Package":q.PACKAGE}]
        q.passed(e,q.PRE)
        with self.assertRaises(ValueError):q.passed(e[1:],q.PRE)
    def test_bounded_refuses_fifo(self):
        with tempfile.TemporaryDirectory() as d:
            fifo=pathlib.Path(d)/"nonregular"
            os.mkfifo(fifo)
            with self.assertRaises(ValueError):q.bounded(fifo)
    def test_bounded_refuses_symlink(self):
        with tempfile.TemporaryDirectory() as d:
            a=pathlib.Path(d)/"log";a.write_text("safe")
            self.assertEqual(q.bounded(a),"safe")
            b=pathlib.Path(d)/"link";b.symlink_to(a)
            with self.assertRaises(OSError):q.bounded(b)
if __name__=="__main__":unittest.main()
