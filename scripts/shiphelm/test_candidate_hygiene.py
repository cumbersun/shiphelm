import importlib.util
from pathlib import Path
import tempfile
import unittest

from candidate_hygiene import scan_candidate

spec = importlib.util.spec_from_file_location('hygiene', Path(__file__).with_name('check-hygiene.py'))
import sys
hygiene = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = hygiene
spec.loader.exec_module(hygiene)


class CandidateHygieneTest(unittest.TestCase):
    def scan(self, root):
        return scan_candidate(root, hygiene.SECRET_PATTERNS, hygiene.FORBIDDEN_PATH_PATTERNS)

    def test_internal_identifier_and_private_key_are_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            path = root / 'sample.ts'
            path.write_text('import x from "@gate/private"\n')
            self.assertEqual(self.scan(root), 1)
            path.write_text('https://service.fulltrust.link\n')
            self.assertEqual(self.scan(root), 1)
            path.write_text('-----BEGIN ' + 'PRIVATE KEY-----\n' + 'A' * 64 + '\n-----END ' + 'PRIVATE KEY-----\n')
            self.assertEqual(self.scan(root), 1)
            path.write_text('public content\n')
            self.assertEqual(self.scan(root), 0)

    def test_exception_is_bound_to_exact_file_and_line(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            rel = Path('apps/backend/internal/logic/abee_daily_summary_prompt.go')
            source = Path(__file__).resolve().parents[2] / rel
            line = next(line for line in source.read_text().splitlines() if 'strings.HasSuffix(host, ".fulltrust.link")' in line)
            target = root / rel
            target.parent.mkdir(parents=True)
            target.write_text(line + '\n')
            self.assertEqual(self.scan(root), 0)
            target.write_text(line + '\nurl := "https://bad.fulltrust.link"\n')
            self.assertEqual(self.scan(root), 1)
            target.unlink()
            (root / 'other.go').write_text(line + '\n')
            self.assertEqual(self.scan(root), 1)


if __name__ == '__main__':
    unittest.main()
