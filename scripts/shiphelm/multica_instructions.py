#!/usr/bin/env python3
"""Read-only comparison and application plan for MultiCA instructions."""
import argparse
import difflib
import json
from pathlib import Path
import shlex
import sys

from pr_link import Failure, mc

ROOT = Path(__file__).resolve().parents[2]
DIR = ROOT / 'docs/automation/multica-instructions'
ROLES = [('in_progress', 'worker'), ('in_review', 'verifier')]


def snapshot():
    workflow = mc('workflow', 'get', 'default')
    if not isinstance(workflow, dict) or not isinstance(workflow.get('steps'), list):
        raise Failure('platform_unavailable', 'invalid workflow')
    result = []
    for key, role in ROLES:
        steps = [x for x in workflow['steps'] if isinstance(x, dict) and x.get('status_key') == key]
        if len(steps) != 1:
            raise Failure('platform_unavailable', f'missing or duplicate workflow step {key}')
        step = steps[0]
        handler = step.get('handler')
        if not isinstance(handler, dict) or handler.get('type') != 'agent' or not handler.get('id') or step.get('route_by_instructions') is not True:
            raise Failure('platform_unavailable', f'invalid handler or routing for {key}')
        agent = mc('agent', 'get', handler['id'])
        if not isinstance(agent, dict) or agent.get('name') != f'ShipHelm {role.title()}' or agent.get('id') != handler['id']:
            raise Failure('platform_unavailable', f'unexpected agent for {key}')
        if not isinstance(step.get('instructions'), str) or not isinstance(agent.get('instructions'), str):
            raise Failure('platform_unavailable', f'missing instructions for {key}')
        result.append((key, role, handler['id'], step['instructions'], agent['instructions']))
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['check', 'plan'])
    args = parser.parse_args()
    try:
        rows = snapshot()
        drift = False
        for key, role, agent_id, step_text, agent_text in rows:
            for name, actual in [(f'{role}-{key}.md', step_text), (f'{role}-agent.md', agent_text)]:
                path = DIR / name
                expected = path.read_text(encoding='utf-8').rstrip('\n')
                actual = actual.rstrip('\n')
                if args.action == 'check' and expected != actual:
                    drift = True
                    print('DRIFT:', name)
                    print(''.join(difflib.unified_diff(actual.splitlines(True), expected.splitlines(True), fromfile='online/'+name, tofile='repo/'+name)))
            if args.action == 'plan':
                cli = '"${MULTICA_CLI_PATH}"'
                for command in [f'workflow handoff set default {key} --instructions-file {shlex.quote(str(DIR / (role+"-"+key+".md")))}', f'agent update {shlex.quote(agent_id)} --instructions-file {shlex.quote(str(DIR / (role+"-agent.md")))}']:
                    print(cli, command)
        if args.action == 'check' and not drift:
            print('Instructions match; handlers and routing verified.')
        return 1 if drift else 0
    except (Failure, OSError) as exc:
        print(f'Unable to inspect instructions: {exc}', file=sys.stderr)
        return 2

if __name__ == '__main__':
    raise SystemExit(main())
