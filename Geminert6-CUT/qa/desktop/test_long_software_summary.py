"""Synthetic parser contract fixtures, not actual media qualification."""
import importlib.util, pathlib, unittest, hashlib
p=pathlib.Path(__file__).with_name("long_software_summary.py")
sp=importlib.util.spec_from_file_location("qual",p); q=importlib.util.module_from_spec(sp);sp.loader.exec_module(q)
class Proof(unittest.TestCase):
    def fixture(self):
        t=q.LONG
        lines=[
            "hour admitted exact 216000 frames / 345600000 stereo sample pairs, zero PCM staging bytes, 1382400000 repeat mix work pairs, 503316480 reserved bytes",
            "hour phase source-verification 1/1","hour phase encode-clips 1/1","hour phase mux 1/1",
            "hour phase verify-presented-frames 216000/216000","hour phase verify-stored-frames 216000/216000",
            "hour phase verify-selected-audio 1/1","hour phase stream-encode-replay-audio 345600000/345600000","hour phase verify-final-av 1/1",
            "ACTUAL 7200 SECONDS 720p30: 216000 independently decoded frames and packets; 345600000 exact stereo presentation pairs, 0 terminal codec pad",
            "independently decoded source and presented PCM match their respective SHA receipts; source files untouched; streamed mix, zero PCM staging",
            "1382400044-byte sparse canonical WAV, 11609600 nonzero synthetic stereo pairs",
            'sampled physical peak 47000000 bytes, logical peak 1400000000 bytes, minimum same-volume free 1300000000 bytes, process tree RSS 170000000 bytes (max 2 descendant processes), duplicate source PCM=false mixed PCM=false, guard=""',
            "final 12345678 bytes SHA "+"1"*64+", video packet SHA "+"2"*64+", correlation [0.9999 0.9999] RMS ratio [1 1], render wall 19m30s, complete fixture+proof wall 25m30s",
        ]
        return [{"Action":"output","Test":t,"Output":x+"\n"} for x in lines]+[{"Action":"pass","Test":t},{"Action":"pass","Package":q.PACKAGE}]
    def test_fixture_shape_only(self):
        r=q.long_summary(self.fixture(),"a"*40)
        self.assertEqual(r["frames"],216000)
        self.assertEqual(r["presentedStereoPairs"],345600000)
    def test_missing_phase_and_wrong_counts_fail(self):
        for index in [0,1,2,3,4,5,6,7,8,9,10,11,12,13,-1,-2]:
            e=self.fixture();e.pop(index)
            with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
    def test_skip_duplicate_failure_and_wrong_hash_rejected(self):
        for action in ["skip","pass","fail"]:
            e=self.fixture()+[{"Action":action,"Test":q.LONG}]
            with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
        with self.assertRaises(ValueError):q.long_summary(self.fixture(),"invalid")
        for old,new in [("0 terminal codec pad","1 terminal codec pad"),("source PCM=false","source PCM=true"),("1300000000","1000000"),("0.9999 0.9999","0.1 1")]:
            e=self.fixture()
            for item in e:
                if item.get("Output"):item["Output"]=item["Output"].replace(old,new)
            with self.assertRaises(ValueError):q.long_summary(e,"a"*40)
    def test_preflight_requires_each_named_pass(self):
        e=[{"Action":"pass","Test":n} for n in q.PRE]+[{"Action":"pass","Package":q.PACKAGE}]
        q.passed(e,q.PRE)
        with self.assertRaises(ValueError):q.passed(e[1:],q.PRE)
if __name__=="__main__":unittest.main()
