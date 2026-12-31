import unittest
from qualification_summary import REQUIRED,summarize
class SummaryTest(unittest.TestCase):
 def test_actual_style_markers(self):
  raw='\n'.join('INSTRUMENTATION_STATUS: stream=\nPASS '+x+'\nINSTRUMENTATION_STATUS_CODE: 0' for x in REQUIRED)+'\nINSTRUMENTATION_CODE: -1\n'
  self.assertTrue(summarize(raw,0)['passed'])
  self.assertFalse(summarize(raw,1)['passed'])
  self.assertFalse(summarize(raw.replace('INSTRUMENTATION_CODE: -1','INSTRUMENTATION_CODE: 0'),0)['passed'])
  self.assertFalse(summarize(raw.replace('PASS '+REQUIRED[2],'not verified'),0)['passed'])
  self.assertFalse(summarize(raw+'\nINSTRUMENTATION_RESULT: stream=\nFAIL native qualification: test error\n',0)['passed'])
  self.assertFalse(summarize(raw+'INSTRUMENTATION_CODE: -1\n',0)['passed'])
 def test_not_build_log(self):self.assertFalse(summarize('APK built\nTest runner compiled\nINSTRUMENTATION_CODE: -1\n',0)['passed'])
if __name__=='__main__':unittest.main()
