import contextlib
import io
import unittest
from unittest.mock import patch
import multica_instructions as m

class InstructionsTests(unittest.TestCase):
    def snapshot(self):
        rows=[]
        for key, role in m.ROLES:
            rows.append((key, role, role+'-id', (m.DIR/f'{role}-{key}.md').read_text(), (m.DIR/f'{role}-agent.md').read_text()))
        return rows
    def run_main(self, action, rows):
        out=io.StringIO()
        with patch.object(m, 'snapshot', return_value=rows), patch('sys.argv', ['tool', action]), contextlib.redirect_stdout(out):
            code=m.main()
        return code, out.getvalue()
    def test_match_and_drift(self):
        rows=self.snapshot()
        self.assertEqual(self.run_main('check',rows)[0],0)
        rows[0]=(*rows[0][:3], 'old instructions', rows[0][4])
        code, out=self.run_main('check',rows)
        self.assertEqual(code,1)
        self.assertIn('worker-in_progress.md',out)
    def test_plan_and_required_gate(self):
        code,out=self.run_main('plan',self.snapshot())
        self.assertEqual(code,0)
        self.assertIn('workflow handoff set',out)
        self.assertIn('agent update',out)
        for key,role in m.ROLES:
            for name in [f'{role}-{key}.md',f'{role}-agent.md']:
                text=(m.DIR/name).read_text()
                self.assertIn('pr_link.py '+('ensure' if role=='worker' else 'verify'),text)
                if role=='verifier':
                    self.assertIn('VERIFIER_RESULT: REJECT',text)
                    self.assertIn('VERIFIER_RESULT: BLOCKED',text)
                    self.assertLess(text.index('pr_link.py verify'),text.index('1. 幂等短路')) if name=='verifier-in_review.md' else None

if __name__ == '__main__': unittest.main()
