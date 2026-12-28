#!/usr/bin/env python3
"""Verify a delivery against the MultiCA PR link and GitHub's current head."""
import argparse
import json
import os
import re
import subprocess
import time

REPO = 'cumbersun/shiphelm'

class Failure(Exception):
    def __init__(self, status, detail):
        super().__init__(detail)
        self.status = status


def command(args):
    try:
        result = subprocess.run(args, capture_output=True, text=True, timeout=20)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise Failure('platform_unavailable', str(exc)) from exc
    if result.returncode:
        raise Failure('platform_unavailable', result.stderr.strip() or 'command failed')
    try:
        return json.loads(result.stdout)
    except ValueError as exc:
        raise Failure('platform_unavailable', 'invalid JSON response') from exc


def mc(*args):
    return command([os.environ.get('MULTICA_CLI_PATH') or 'multica', *args, '--output', 'json'])


def gh(pr):
    data = command([os.environ.get('MULTICA_GH_PATH') or '/usr/bin/gh', '-R', REPO,
                    'pr', 'view', str(pr), '--json', 'state,headRefOid,baseRefName,url'])
    if not isinstance(data, dict) or not all(isinstance(data.get(k), str) for k in ('state','headRefOid','baseRefName','url')):
        raise Failure('platform_unavailable', 'invalid GitHub PR response')
    return data


def links(issue):
    data = mc('issue', 'pull-requests', issue)
    if not isinstance(data, dict) or not isinstance(data.get('pull_requests'), list):
        raise Failure('platform_unavailable', 'invalid MultiCA PR list')
    records = data['pull_requests']
    if any(not isinstance(x, dict) or not isinstance(x.get('repo_owner'), str) or not isinstance(x.get('repo_name'), str) or type(x.get('number')) is not int for x in records):
        raise Failure('platform_unavailable', 'invalid MultiCA PR record')
    return records


def matches(records, pr):
    return any(x['repo_owner'].lower() == 'cumbersun' and x['repo_name'].lower() == 'shiphelm' and x['number'] == pr for x in records)


def read_links(issue, attempts, interval):
    for i in range(attempts):
        try:
            return links(issue)
        except Failure:
            if i + 1 == attempts:
                raise
            time.sleep(interval)


def check(mode, issue, pr, sha, attempts=3, interval=1):
    evidence = {'issue': issue, 'repo': REPO, 'pr': pr, 'head_sha': sha, 'status': 'platform_unavailable', 'linked': False}
    try:
        first = gh(pr)
        if first['state'] != 'OPEN' or first['baseRefName'] != 'main':
            raise Failure('invalid_pr', 'PR must be OPEN and target main')
        if first['headRefOid'].lower() != sha.lower():
            raise Failure('head_mismatch', 'delivery SHA differs from GitHub head')
        records = read_links(issue, attempts, interval)
        if mode == 'ensure' and not matches(records, pr):
            last_error = None
            for i in range(attempts):
                try:
                    mc('issue', 'pull-requests', 'link', issue, first['url'])
                    last_error = None
                except Failure as exc:
                    last_error = exc
                # Always read back: a failed request may nevertheless have succeeded.
                records = read_links(issue, attempts, interval)
                if matches(records, pr):
                    break
                if i + 1 < attempts:
                    time.sleep(interval)
            if not matches(records, pr) and last_error:
                raise Failure('link_failed', str(last_error))
        if not matches(records, pr):
            raise Failure('link_mismatch' if records else 'not_linked', 'target PR is absent from MultiCA associations')
        second = gh(pr)
        if second['headRefOid'] != first['headRefOid']:
            raise Failure('head_changed', 'GitHub head changed during verification')
        if second['state'] != 'OPEN' or second['baseRefName'] != 'main' or second['url'] != first['url']:
            raise Failure('invalid_pr', 'PR state, base or URL changed during verification')
        evidence.update(status='ok', linked=True, github_checks=2)
    except Failure as exc:
        evidence.update(status=exc.status, detail=str(exc))
    return evidence


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('mode', choices=['ensure', 'verify'])
    parser.add_argument('--issue', required=True)
    parser.add_argument('--pr', required=True, type=int)
    parser.add_argument('--head-sha', required=True)
    parser.add_argument('--attempts', type=int, default=3)
    parser.add_argument('--interval', type=float, default=1)
    parser.add_argument('--json', action='store_true')
    a = parser.parse_args()
    if a.pr < 1 or not re.fullmatch(r'[0-9a-fA-F]{40}', a.head_sha) or not 1 <= a.attempts <= 5 or not 0 <= a.interval <= 5:
        parser.error('invalid PR, SHA, attempts (1-5), or interval (0-5)')
    result = check(a.mode, a.issue, a.pr, a.head_sha, a.attempts, a.interval)
    print(json.dumps(result, ensure_ascii=False))
    return 0 if result['status'] == 'ok' else 1

if __name__ == '__main__':
    raise SystemExit(main())
