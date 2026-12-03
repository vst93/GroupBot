#!/usr/bin/env python3
"""Check the real native reflection scheduler against a one-claim daily limit."""

import argparse
import contextlib
import json
import os
from pathlib import Path
import re
import runpy
import sqlite3
import subprocess
import tempfile
import time
import urllib.request

helpers = runpy.run_path(str(Path(__file__).with_name('native-private-chat.py')))
RUN_SECONDS = 90
WINDOW_SECONDS = 4


def run(args, report, root, endpoint, requests):
    profile, work, data = (root / name for name in ('profile', 'workspace', 'data'))
    work.mkdir()
    helpers['prepare_profile'](profile, endpoint)
    env = helpers['test_env'](GROUPBOT_LISTEN='127.0.0.1:0')
    subprocess.run([args.groupbot, 'init', '--data-dir', data], env=env,
                   check=True, capture_output=True, timeout=15)
    owner = (data / 'owner.token').read_text().strip()
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with tempfile.TemporaryFile() as log, helpers['child_process'](
        [args.groupbot, 'serve', '--data-dir', data], cwd=work, env=env, stdout=log, stderr=log,
    ):
        def listening():
            match = re.search(rb'groupbot listening.*?address=(127\.0\.0\.1:\d+)', os.pread(log.fileno(), 8192, 0))
            return match[1].decode() if match else None

        address = helpers['poll'](listening, 12)

        def api(path, body=None, *, method=None, key=None):
            headers = {'Authorization': f'Bearer {owner}', 'Content-Type': 'application/json'}
            if key:
                headers['Idempotency-Key'] = key
            req = urllib.request.Request(f'http://{address}/api/v1{path}',
                data=None if body is None else json.dumps(body).encode(), headers=headers, method=method)
            try:
                with opener.open(req, timeout=5) as response:
                    return json.load(response)
            except urllib.error.HTTPError as err:
                err.close()
                raise AssertionError(f'{method or ("POST" if body is not None else "GET")} {path.rsplit("/", 1)[-1]} HTTP {err.code}') from None

        assert api('/status')['native_chat_ready'], 'Native execution ready'
        binding = api('/profiles', {'name': 'Reflection qualification', 'binary_path': str(args.pi),
            'agent_dir': str(profile), 'cwd': str(work), 'trust_mode': 'personal_trusted_local',
            'trust_acknowledged': True, 'max_run_seconds': RUN_SECONDS})
        agent = api('/agents', {'name': 'Reflection member', 'runtime': 'pi-native',
            'profile_id': binding['id'], 'profile_generation': binding['generation']})['id']
        group = api('/groups', {'name': 'Reflection qualification', 'native': True, 'member_ids': [agent]})
        path = f'/groups/{group["id"]}'
        chat = f'/conversations/{group["main_conversation_id"]}/messages'
        control = api(path + '/reflection-control')
        assert not control['enabled'], 'Reflection is disabled by default'
        assert api(path + '/strategy/history')['items'] == [], 'No prior strategy history'

        def wait_run(run_id):
            def terminal():
                item = api('/runs/' + run_id)
                return item if item['status'] not in ('queued', 'running') else None
            return helpers['poll'](terminal, RUN_SECONDS + 5)

        report['phase'] = 'enqueue'
        sources = []
        for n in (1, 2):
            prompt = (f'Fixture request {n}. In this turn call groupbot_collaborate exactly once with '
                      'operation request_reflection and arguments {}. After the tool returns, reply only QUEUED. '
                      'In a future Owner-enabled reflection pass, give a short candidate that recommends retaining '
                      'independent test review. During that future pass, do not call tools.')
            run_id = api(chat, {'content': prompt, 'mentions': [agent]}, key=f'queue-{n}')['run']['id']
            settled = wait_run(run_id)
            report['source_runs'].append({'status': settled['status'], 'error_code': settled['error_code']})
            assert settled['status'] == 'completed', 'Source Run completion'
            sources.append(run_id)

        def reflections():
            return (api(path + '/reflections'))['items']

        def queue_state(items):
            return [{'status': item['status'], 'attempt': item['attempt'], 'bound': bool(item['dispatch_run_id'])}
                    for item in items]

        audit = api(path + '/native-collaboration-audit')['items']
        assert [(row['run_id'], row['operation'], row['outcome']) for row in audit] == [
            (run_id, 'request_reflection', 'succeeded') for run_id in sources
        ], 'Both native enqueue operations were audited'
        report['native_enqueue_count'] = len(audit)
        time.sleep(WINDOW_SECONDS)
        queued = reflections()
        report['disabled_queue'] = queue_state(queued)
        assert [item['source_run_id'] for item in queued] == sources, 'Two source-bound requests'
        assert report['disabled_queue'] == [{'status': 'queued', 'attempt': 0, 'bound': False}] * 2
        assert len(requests) == 4, 'No reflection model request while disabled'

        report['phase'] = 'dispatch'
        enabled = api(path + '/reflection-control', {'expected_revision': control['revision'], 'enabled': True,
            'daily_run_limit': 1}, method='PATCH')
        assert enabled['enabled'] and enabled['daily_run_limit'] == 1, 'Owner enabled one daily claim'

        def settled_reflection():
            first = reflections()[0]
            return first if first['status'] in ('completed', 'rejected', 'cancelled') else None

        first = helpers['poll'](settled_reflection, RUN_SECONDS + 15)
        report['reflection_status'] = first['status']
        report['reflection_error'] = first['error_code']
        assert first['status'] == 'completed', 'Reflection settled as completed'
        assert first['dispatch_run_id'] and first['dispatch_run_id'] not in sources, 'Distinct bound Run'
        dispatched = wait_run(first['dispatch_run_id'])
        assert dispatched['status'] == 'completed' and dispatched['agent_id'] == agent, 'Selected member completed'
        replies = [m['content'] for m in api(chat)['items']
                   if m['role'] == 'assistant' and m['source_run_id'] == first['dispatch_run_id']]
        assert replies == [first['result']] and first['result'].strip(), 'Reflection stored the linked assistant reply'
        report['linked_result_bytes'] = len(first['result'].encode('utf-8'))

        report['phase'] = 'review'
        proposal = api(f'/reflections/{first["id"]}/strategy', {'reflection_id': first['id'],
            'title': 'Fixture test review', 'proposal': first['result']})
        assert proposal['status'] == 'candidate', 'Owner records a candidate strategy'
        approved = api(f'/strategy-proposals/{proposal["id"]}/review',
                       {'decision': 'approve', 'expected_revision': proposal['revision']})
        assert approved['status'] == 'approved', 'Owner reviewed the candidate'
        assert api(path + '/strategy/history')['items'] == [], 'Review leaves strategy history empty'
        report['strategy_review'] = {'status': approved['status'], 'applied_policy_unchanged': True}

        time.sleep(WINDOW_SECONDS)
        report['enabled_queue'] = queue_state(reflections())
        assert report['enabled_queue'] == [{'status': 'completed', 'attempt': 1, 'bound': True},
            {'status': 'queued', 'attempt': 0, 'bound': False}], 'Daily claim ceiling preserved pending work'
        assert len(requests) == 5 and all(r['forwarded'] and r.get('http_status') == 200
            and r.get('response_model') == 'group/dsv41' for r in requests), 'Four foreground requests and one background request'
        assert not requests[-1].get('tool_call_observed'), 'No model tool call during reflection'

        with contextlib.closing(sqlite3.connect((data / 'data/groupbot.db').as_uri() + '?mode=ro', uri=True)) as db:
            counts = db.execute('SELECT claims FROM reflection_daily_claims WHERE group_id=?', (group['id'],)).fetchall()
        assert counts == [(1,)], 'Exactly one durable daily claim'
        report['durable_claim_count'] = 1
        report['phase'] = 'passed'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--groupbot', type=lambda path: Path(path).resolve(), required=True)
    parser.add_argument('--pi', type=lambda path: Path(path).resolve(), required=True)
    args = parser.parse_args()
    key = os.environ.get('GROUPBOT_BENCHMARK_GATEWAY_KEY')
    if not key:
        parser.error('set GROUPBOT_BENCHMARK_GATEWAY_KEY for the authorized loopback gateway')
    report = {'started_at': helpers['utc_now'](), 'phase': 'setup', 'source_runs': [],
              'idle_observation_seconds_per_window': WINDOW_SECONDS, 'actual_cost_usd': None}
    with tempfile.TemporaryDirectory(prefix='gb-reflection-qa-') as directory, helpers['observe_gateway'](key, 6) as relay:
        endpoint, report['requests'] = relay
        try:
            run(args, report, Path(directory), endpoint, report['requests'])
        except (AssertionError, OSError, ValueError, sqlite3.Error, subprocess.SubprocessError) as err:
            report['failure'] = str(err) if type(err) is AssertionError else type(err).__name__
    print(json.dumps(report))
    raise SystemExit(report['phase'] != 'passed')


if __name__ == '__main__':
    main()
