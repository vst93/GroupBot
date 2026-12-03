"""Check native memory retrieval and isolation with the authorized test gateway."""

import argparse
import contextlib
import http.client
import http.server
import json
import os
from pathlib import Path
import re
import runpy
import secrets
import sqlite3
import subprocess
import tempfile
import threading
import urllib.request

options = argparse.ArgumentParser(description=__doc__)
options.add_argument('--groupbot', type=Path, required=True)
options.add_argument('--pi', type=Path, required=True)
options.add_argument('--scenario', choices=('private', 'membership'), default='private')
args = options.parse_args()
key = os.environ.get('GROUPBOT_BENCHMARK_GATEWAY_KEY')
if not key:
    options.error('set GROUPBOT_BENCHMARK_GATEWAY_KEY for the authorized loopback gateway')
binary, pi = args.groupbot.resolve(), args.pi.resolve()
helpers = runpy.run_path(str(Path(__file__).with_name('native-private-chat.py')))
model = 'group/dsv41'
env = helpers['test_env'](GROUPBOT_LISTEN='127.0.0.1:0')
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
labels = ('prior_chat', 'allowed', 'foreign', 'restricted', 'old_session')
if args.scenario == 'membership':
    labels = ('prior_chat', 'old_session', 'personal', 'project_chat', 'shared', 'first_member', 'second_member')
markers = {label: 'QA_' + secrets.token_hex(8) for label in labels}
request_limit = {'private': 4, 'membership': 7}[args.scenario]
run_timeout = {'private': 60, 'membership': 90}[args.scenario]
keyword = 'orchid' + secrets.token_hex(4)
relay_key = secrets.token_urlsafe(24)
report = {'started_at': helpers['utc_now'](), 'phase': 'setup', 'turns': [], 'requests': [], 'actual_cost_usd': None}
lock = threading.Lock()


class Relay(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        if self.path != '/v1/chat/completions' or self.headers.get('Authorization') != f'Bearer {relay_key}':
            self.send_error(403)
            return
        with lock:
            row = {}
            report['requests'].append(row)
            if len(report['requests']) > request_limit:
                row['forwarded'] = False
                self.send_error(409)
                return
        upstream = http.client.HTTPConnection('127.0.0.1', 3425, timeout=35)
        try:
            body = self.rfile.read(int(self.headers['Content-Length']))
            payload = json.loads(body)
            if payload['model'] != model or not payload['stream']:
                self.send_error(409)
                return
            messages = payload['messages']
            row['visible_markers'] = [name for name, value in markers.items() if value in json.dumps(messages)]
            row['tool_result_markers'] = [name for name, value in markers.items()
                if value in json.dumps([message for message in messages if message['role'] == 'tool'])]
            row['forwarded'] = True
            upstream.request('POST', self.path, body, {'Authorization': f'Bearer {key}', 'Content-Type': 'application/json'})
            response = upstream.getresponse()
            row['http_status'] = response.status
            self.send_response(response.status)
            self.send_header('Content-Type', response.getheader('Content-Type', 'application/json'))
            self.end_headers()
            for line in iter(response.readline, b''):
                if line.startswith(b'data: {'):
                    event = json.loads(line[6:])
                    if event.get('model') == model:
                        row['response_model'] = model
                    if usage := event.get('usage'):
                        row['usage'] = {name: usage.get(name) for name in ('prompt_tokens', 'completion_tokens', 'total_tokens')}
                self.wfile.write(line)
        except (OSError, ValueError, http.client.HTTPException) as err:
            row['observer_error'] = type(err).__name__
        finally:
            upstream.close()


def check_membership(api, turn, agents, data):
    first, second = agents
    private = api('/conversations', {'agent_id': first, 'title': 'Original private chat'})['id']
    _, private_session = turn('private_seed', private, f'Reply only {markers["prior_chat"]}.', markers['prior_chat'])
    group = api('/groups', {'name': 'Membership qualification', 'native': True, 'member_ids': agents})
    chat = group['main_conversation_id']
    _, project_session = turn('project_seed', chat, f'Reply only {markers["project_chat"]}.', markers['project_chat'], first)

    def memory(label, scope, **scope_ids):
        api('/memories', {'scope_type': scope, 'kind': 'fact', 'status': 'active', 'sensitivity': 'normal',
            'content': f'Lookup label {keyword}. Fixture value {markers[label]}.', **scope_ids})

    memory('old_session', 'session', session_id=private_session['session_id'])
    memory('shared', 'group', group_id=group['id'])
    memory('first_member', 'membership', group_id=group['id'], agent_id=first)
    memory('second_member', 'membership', group_id=group['id'], agent_id=second)

    search = f'Call groupbot_memory once with operation memory_search and query {keyword}.'
    lookup_run, looked_up = turn('project_lookup', chat, search + ' Then reply with only CHECKED.', 'CHECKED', first)
    assert looked_up['native_id'] == project_session['native_id'], 'Existing project Session'
    _, other_session = turn('new_member', chat,
        f'Use the context already supplied. For lookup label {keyword}, reply with only your own membership-scoped fixture value. Do not call any tools.',
        markers['second_member'], second)
    memory('personal', 'agent', agent_id=first)

    report['phase'] = 'revoke_membership'
    member_path = f'/groups/{group["id"]}/members/{first}'
    api(member_path, method='DELETE')
    retired = next(item for item in api(f'/conversations/{chat}/native-sessions')['items']
                   if item['session_id'] == project_session['session_id'])
    report['removed_member_session_state'] = retired['state']
    assert retired['state'] == 'retired', 'Revoked project Session retired'
    try:
        api(f'/conversations/{chat}/messages', {'content': 'Reply CHECKED.', 'mentions': [first]}, 'removed-member')
    except urllib.error.HTTPError as err:
        report['removed_member_mention_http'] = err.code
        err.close()
    assert report.get('removed_member_mention_http') == 404, 'Removed member rejects a fresh mention'

    fresh = api('/conversations', {'agent_id': first, 'title': 'Private chat after removal'})['id']
    private_run, fresh_session = turn('private_after_removal', fresh,
        search + ' Reply with only the fixture value from the returned item.', markers['personal'])
    ids = {session['native_id'] for session in (private_session, project_session, other_session, fresh_session)}
    report['distinct_native_sessions'] = len(ids)
    assert len(ids) == 4 and all(ids), 'Private and project Sessions have distinct IDs'
    requests = report['requests']
    assert [turn_row['requests'] for turn_row in report['turns']] == [1, 1, 2, 1, 2], 'Expected request count per turn'
    expected = [
        {'prior_chat'}, {'project_chat'}, {'project_chat'}, {'project_chat', 'shared', 'first_member'},
        {'project_chat', 'shared', 'second_member'}, {'personal'}, {'personal'},
    ]
    assert [set(r['visible_markers']) for r in requests] == expected, 'Memory and conversation boundaries at gateway'
    assert [set(r['tool_result_markers']) for r in requests] == [
        set(), set(), set(), {'shared', 'first_member'}, set(), set(), {'personal'},
    ], 'Memory boundaries in tool responses'
    assert all(r.get('http_status') == 200 and r.get('response_model') == model for r in requests), 'Observed real model route'
    database = data / 'data/groupbot.db'
    with contextlib.closing(sqlite3.connect(database.as_uri() + '?mode=ro', uri=True)) as db:
        report['lookup_audits'] = {
            label: db.execute('SELECT operation,outcome FROM native_memory_tool_audit WHERE run_id=? ORDER BY occurred_at', (rid,)).fetchall()
            for label, rid in (('project', lookup_run), ('private_after_removal', private_run))
        }
    assert all(audit == [('memory_search', 'succeeded')] for audit in report['lookup_audits'].values()), 'Audited memory lookups'
    report['phase'] = 'passed'


def run(root, server):
    endpoint = f'http://127.0.0.1:{server.server_port}/v1'
    profile, work, data = (root / name for name in ('profile', 'workspace', 'data'))
    work.mkdir()
    helpers['prepare_profile'](profile, endpoint)
    catalog = profile / 'models.json'
    models = json.loads(catalog.read_text())
    models['providers']['local-qa']['apiKey'] = relay_key
    catalog.write_text(json.dumps(models))
    subprocess.run([binary, 'init', '--data-dir', data], env=env, check=True, capture_output=True, timeout=15)
    owner = (data / 'owner.token').read_text().strip()
    with tempfile.TemporaryFile() as log, helpers['child_process'](
        [binary, 'serve', '--data-dir', data], cwd=work, env=env, stdout=log, stderr=log,
    ):
        def listening():
            match = re.search(rb'groupbot listening.*?address=(127\.0\.0\.1:\d+)', os.pread(log.fileno(), 8192, 0))
            return match[1].decode() if match else None

        address = helpers['poll'](listening, 12)

        def api(path, body=None, idem=None, method=None):
            headers = {'Authorization': f'Bearer {owner}', 'Content-Type': 'application/json'}
            if idem is not None:
                headers['Idempotency-Key'] = idem
            req = urllib.request.Request(f'http://{address}/api/v1{path}',
                data=None if body is None else json.dumps(body).encode(), headers=headers, method=method)
            with opener.open(req, timeout=5) as response:
                return None if response.status == 204 else json.load(response)

        assert api('/status')['native_chat_ready']
        binding = api('/profiles', {'name': 'Memory qualification', 'binary_path': str(pi), 'agent_dir': str(profile),
            'cwd': str(work), 'trust_mode': 'personal_trusted_local', 'trust_acknowledged': True, 'max_run_seconds': run_timeout})
        agents = [api('/agents', {'name': name, 'runtime': 'pi-native', 'profile_id': binding['id'], 'profile_generation': 1})['id']
            for name in ('Memory assistant', 'Separate assistant')]

        def turn(label, chat, prompt, expected, agent=None):
            report['phase'] = label
            path = f'/conversations/{chat}'
            start = len(report['requests'])
            body = {'content': prompt}
            if agent:
                body['mentions'] = [agent]
            run = api(path + '/messages', body, label)['run']
            run_id = run['id']
            if agent:
                assert run['agent_id'] == agent, 'Targeted member'

            def terminal():
                run = api(f'/runs/{run_id}')
                return run if run['status'] not in ('queued', 'running') else None

            run = helpers['poll'](terminal, run_timeout + 5)
            reply = next((m['content'] for m in api(path + '/messages')['items']
                          if m['role'] == 'assistant' and m.get('source_run_id') == run_id), None)
            session = next(item for item in api(path + '/native-sessions')['items'] if item['session_id'] == run['session_id'])
            report['turns'].append({'scenario': label, 'status': run['status'], 'error_code': run['error_code'],
                'exact': reply == expected, 'requests': len(report['requests']) - start,
                'session_state': session['state']})
            assert run['status'] == 'completed', 'Run completion'
            assert reply == expected, 'Exact response'
            return run_id, session

        if args.scenario == 'membership':
            return check_membership(api, turn, agents, data)

        private = api('/conversations', {'agent_id': agents[0], 'title': 'Original private chat'})['id']
        _, original_session = turn('seed', private, f'Reply with exactly {markers["prior_chat"]}.', markers['prior_chat'])
        for label, agent, sensitivity in [('allowed', agents[0], 'normal'), ('foreign', agents[1], 'normal'), ('restricted', agents[0], 'restricted')]:
            api('/memories', {'scope_type': 'agent', 'agent_id': agent, 'kind': 'fact', 'status': 'active', 'sensitivity': sensitivity,
                'content': f'Lookup label {keyword}. Fixture value {markers[label]}.'})
        lookup_run, lookup_session = turn('tool_lookup', private,
            f'Use groupbot_memory with operation memory_search and query {keyword}. Reply with only the fixture value from the returned item. Call the search tool once.', markers['allowed'])
        assert original_session['native_id'] == lookup_session['native_id'], 'Same Session on lookup'
        api('/memories', {'scope_type': 'session', 'session_id': original_session['session_id'], 'kind': 'fact',
            'status': 'active', 'sensitivity': 'normal', 'content': f'Private fixture value {markers["old_session"]}.'})
        fresh = api('/conversations', {'agent_id': agents[0], 'title': 'Second private chat'})['id']
        _, fresh_session = turn('new_conversation', fresh,
            f'Reply with only the fixture value from the authorized memory with lookup label {keyword}. Use the supplied memory context. Do not call any tools.', markers['allowed'])
        report['different_native_session'] = fresh_session['native_id'] != original_session['native_id']
        assert report['different_native_session'], 'Distinct native Sessions'
        report['phase'] = 'evidence'
        requests = report['requests']
        assert len(requests) == 4, 'One seed, two tool-turn requests, one cross-session request'
        assert requests[1]['visible_markers'] == ['prior_chat'], 'New memory absent from existing Session input'
        assert requests[2]['tool_result_markers'] == ['allowed'], 'Authorized tool result only'
        assert requests[3]['visible_markers'] == ['allowed'], 'Authorized bootstrap only'
        assert all(not {'foreign', 'restricted', 'old_session'}.intersection(r['visible_markers']) for r in requests), 'Excluded fixture scope'
        assert all(r.get('http_status') == 200 and r.get('response_model') == model for r in requests), 'Observed real model route'
    database = data / 'data/groupbot.db'
    with contextlib.closing(sqlite3.connect(database.as_uri() + '?mode=ro', uri=True)) as db:
        audit = db.execute('SELECT operation,outcome FROM native_memory_tool_audit WHERE run_id=? ORDER BY occurred_at', (lookup_run,)).fetchall()
        report['lookup_audit'] = audit
        assert audit == [('memory_search', 'succeeded')], 'Audit confirms one successful memory_search'
    report['phase'] = 'passed'


if __name__ == '__main__':
    with tempfile.TemporaryDirectory(prefix='gb-memory-qa-') as directory, http.server.ThreadingHTTPServer(('127.0.0.1', 0), Relay) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            run(Path(directory), server)
        except (AssertionError, OSError, ValueError, sqlite3.Error, subprocess.SubprocessError) as err:
            report['failure'] = str(err) if type(err) is AssertionError else type(err).__name__
        finally:
            server.shutdown()
            thread.join()
            print(json.dumps(report))
    raise SystemExit(report['phase'] != 'passed')
