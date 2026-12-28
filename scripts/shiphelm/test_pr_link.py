import unittest
from unittest.mock import patch
import pr_link

SHA = 'a' * 40
PR = {'state':'OPEN', 'headRefOid':SHA, 'baseRefName':'main', 'url':'https://github.com/cumbersun/shiphelm/pull/42'}
LINK = {'repo_owner':'cumbersun', 'repo_name':'shiphelm', 'number':42}

class LinkTests(unittest.TestCase):
    def run_check(self, mode, responses, github=None):
        with patch.object(pr_link, 'gh', side_effect=github or [PR, PR]), patch.object(pr_link, 'mc', side_effect=responses) as mc, patch.object(pr_link.time, 'sleep'):
            result = pr_link.check(mode, 'SH-49', 42, SHA, 3, 0)
        return result, mc

    def test_existing_link_is_idempotent(self):
        result, mc = self.run_check('ensure', [{'pull_requests':[LINK]}])
        self.assertEqual(result['status'], 'ok')
        self.assertEqual(mc.call_count, 1)

    def test_delayed_link_and_readback(self):
        result, _ = self.run_check('ensure', [{'pull_requests':[]}, {}, {'pull_requests':[]}, {}, {'pull_requests':[LINK]}])
        self.assertEqual(result['status'], 'ok')

    def test_exhaustion_and_failure(self):
        result, _ = self.run_check('ensure', [{'pull_requests':[]}, {}, {'pull_requests':[]}, {}, {'pull_requests':[]}, {}, {'pull_requests':[]}])
        self.assertEqual(result['status'], 'not_linked')
        fail = pr_link.Failure('platform_unavailable', 'failed')
        result, _ = self.run_check('ensure', [{'pull_requests':[]}, fail, {'pull_requests':[]}, fail, {'pull_requests':[]}, fail, {'pull_requests':[]}])
        self.assertEqual(result['status'], 'link_failed')

    def test_verify_never_links_and_rejects_wrong(self):
        for records, expected in [([], 'not_linked'), ([dict(LINK,number=43)], 'link_mismatch'), ([dict(LINK,repo_owner='other')], 'link_mismatch')]:
            result, mc = self.run_check('verify', [{'pull_requests':records}])
            self.assertEqual(result['status'], expected)
            self.assertEqual(mc.call_count, 1)

    def test_read_failure_and_malformed(self):
        for response in [pr_link.Failure('platform_unavailable', 'offline'), {}, {'pull_requests':[{}]}]:
            result, _ = self.run_check('verify', [response, response, response])
            self.assertEqual(result['status'], 'platform_unavailable')

    def test_head_checks(self):
        result, _ = self.run_check('verify', [], [dict(PR,headRefOid='b'*40)])
        self.assertEqual(result['status'], 'head_mismatch')
        result, _ = self.run_check('verify', [{'pull_requests':[LINK]}], [PR, dict(PR,headRefOid='b'*40)])
        self.assertEqual(result['status'], 'head_changed')
        result, _ = self.run_check('verify', [], [dict(PR,state='MERGED')])
        self.assertEqual(result['status'], 'invalid_pr')

if __name__ == '__main__': unittest.main()
