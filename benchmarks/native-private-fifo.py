#!/usr/bin/env python3
"""Check same-session native FIFO through the Owner API and authorized gateway."""

import argparse
import json
import os
from pathlib import Path
import re
import runpy
import secrets
import subprocess
import tempfile
import threading
import time
import urllib.request

helpers = runpy.run_path(str(Path(__file__).with_name('native-private-chat.py')))


def run(args, root, endpoint, relay_key, requests, markers, release, report):
    profile, work, data = (root / name for name in ('profile', 'work', 'data'))
    work.mkdir()
    helpers['prepare_profile'](profile, endpoint, relay_key)
    env = helpers['test_env'](GROUPBOT_LISTEN='127.0.0.1:0')
    subprocess.run([args.groupbot, 'init', '--data-dir', data], env=env,
                   capture_output=True, check=True, timeout=15)
    owner = (data / 'owner.token').read_text().strip()
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with tempfile.TemporaryFile() as log, helpers['child_process'](
        [args.groupbot, 'serve', '--data-dir', data], cwd=work, env=env, stdout=log, stderr=log,
    ):
        def listening():
            address = re.search(rb'groupbot listening.*?address=(127\.0\.0\.1:\d+)', os.pread(log.fileno(), 8192, 0))
            return address[1].decode() if address else None

        address = helpers['poll'](listening, 12)

        def api(path, body=None, key=None):
            headers = {'Authorization': f'Bearer {owner}', 'Content-Type': 'application/json'}
            if key:
                headers['Idempotency-Key'] = key
            request = urllib.request.Request(f'http://{address}/api/v1{path}',
                data=None if body is None else json.dumps(body).encode(), headers=headers)
            with opener.open(request, timeout=5) as response:
                return json.load(response)

        assert api('/status')['native_chat_ready'], 'Native execution ready'
        binding = api('/profiles', {'name': 'FIFO fixture', 'binary_path': str(args.pi), 'agent_dir': str(profile),
            'cwd': str(work), 'trust_mode': 'personal_trusted_local', 'trust_acknowledged': True, 'max_run_seconds': 75})
        agent = api('/agents', {'name': 'FIFO fixture', 'runtime': 'pi-native', 'profile_id': binding['id'],
            'profile_generation': binding['generation']})
        chat = api('/conversations', {'agent_id': agent['id'], 'title': 'FIFO fixture'})
        chat_path = '/conversations/' + chat['id']
        prompts = [f'Do not call tools. Respond with exactly {marker}.' for marker in markers]

        def send(index):
            return api(chat_path + '/messages', {'content': prompts[index]}, f'fifo-{index}')

        def get_run(run_id):
            return api('/runs/' + run_id)

        ids = [send(0)['run']['id']]
        report['phase'] = 'hold_first'
        try:
            first_status = helpers['poll'](lambda: requests and requests[0].get('http_status'), 65)
            assert first_status == 200, 'First gateway response available to hold'
            ids += [send(index)['run']['id'] for index in (1, 2)]
            time.sleep(2)
            report['held_run_states'] = [get_run(run_id)['status'] for run_id in ids]
            assert report['held_run_states'] == ['running', 'queued', 'queued'], 'Both follow-ups stayed queued'
            assert len(requests) == 1, 'Only the first request reached the observer while held'
            assert api(chat_path + '/native-sessions')['items'][0]['state'] == 'busy', 'Session held by first Run'
            replay = send(1)
            assert replay['replayed'] and replay['run']['id'] == ids[1], 'Queued replay kept the same Run'
            report['queued_replay_same_run'] = True
        finally:
            release.set()

        report['phase'] = 'settlement'
        for index, run_id in enumerate(ids):
            def terminal():
                item = get_run(run_id)
                return item if item['status'] not in ('queued', 'running') else None

            item = helpers['poll'](terminal, 80)
            replies = [m['content'] for m in api(chat_path + '/messages')['items']
                       if m['role'] == 'assistant' and m['source_run_id'] == run_id]
            report['runs'].append({'status': item['status'], 'fence': item.get('native_fence'),
                                   'error_code': item['error_code'], 'exact': replies == [markers[index]]})
            assert item['status'] == 'completed' and item['native_fence'] == index + 1, 'Runs completed with sequential fences'
            assert replies == [markers[index]], 'One exact reply per Run'

        events = api(chat_path + '/events?after=0&limit=200')['items']
        transitions = [(e['type'], ids.index(e['data']['id']) + 1) for e in events
                       if e['type'] in ('run.started', 'run.completed')]
        assert transitions == [(event, index) for index in (1, 2, 3)
                               for event in ('run.started', 'run.completed')], 'Each completion preceded the next start'
        report['event_order'] = transitions
        sessions = api(chat_path + '/native-sessions')['items']
        assert len(sessions) == 1 and sessions[0]['state'] == 'ready' and sessions[0]['native_id'], 'One ready native Session'
        assert all(get_run(run_id)['session_id'] == sessions[0]['session_id'] for run_id in ids), 'Runs used the same Session'
        report['ready_sessions'] = len(sessions)
        replay = send(2)
        assert replay['replayed'] and replay['run']['id'] == ids[2], 'Settled replay kept the same Run'
        time.sleep(2)
        assert len(requests) == 3 and all(r['forwarded'] and r.get('http_status') == 200
            and r.get('response_model') == 'group/dsv41' and not r.get('tool_call_observed') for r in requests), 'Exactly three real model requests'
        assert [r['user_marker_counts'] for r in requests] == [[1, 0, 0], [1, 1, 0], [1, 1, 1]], 'No early injection or duplicate history'
        report['settled_replay_same_run'] = True
        report['phase'] = 'passed'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--groupbot', type=lambda path: Path(path).resolve(), required=True)
    parser.add_argument('--pi', type=lambda path: Path(path).resolve(), required=True)
    args = parser.parse_args()
    key = os.environ.get('GROUPBOT_BENCHMARK_GATEWAY_KEY')
    if not key:
        parser.error('set GROUPBOT_BENCHMARK_GATEWAY_KEY for the authorized loopback gateway')
    relay_key = secrets.token_urlsafe(24)
    markers = ['QA_' + secrets.token_hex(6) for _ in range(3)]
    release = threading.Event()
    report = {'started_at': helpers['utc_now'](), 'phase': 'setup', 'runs': [], 'actual_cost_usd': None}
    with tempfile.TemporaryDirectory(prefix='gb-native-fifo-') as directory, helpers['observe_gateway'](
        key, 3, relay_key=relay_key, markers=markers, release_first=release,
    ) as (endpoint, requests):
        report['requests'] = requests
        try:
            run(args, Path(directory), endpoint, relay_key, requests, markers, release, report)
        except (AssertionError, OSError, ValueError, subprocess.SubprocessError) as err:
            report['failure'] = str(err) if type(err) is AssertionError else type(err).__name__
        finally:
            release.set()
    print(json.dumps(report))
    raise SystemExit(report['phase'] != 'passed')


if __name__ == '__main__':
    main()
