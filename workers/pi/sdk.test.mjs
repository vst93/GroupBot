import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { Type } from 'typebox';
import { AssistantMessageEventStream } from '@earendil-works/pi-ai';
import {
  createAgentSession, createExtensionRuntime, ModelRuntime,
  SessionManager, SettingsManager,
} from '@earendil-works/pi-coding-agent';

// Real Pi SDK and agent loop; only the provider is deterministic and offline.
// These counts are synthetic, never evidence of actual provider billing or savings.
const usage = {
  input: 20, output: 5, cacheRead: 3, cacheWrite: 0, totalTokens: 28,
  cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
};

function provider(respond, contexts) {
  return (model, context, options) => {
    contexts.push(structuredClone(context));
    const stream = new AssistantMessageEventStream();
    const message = {
      role: 'assistant', content: [], api: model.api, provider: model.provider,
      model: model.id, usage: structuredClone(usage), stopReason: 'stop', timestamp: Date.now(),
    };
    queueMicrotask(async () => {
      try {
        const response = await respond(context, options.signal);
        if (options.signal?.aborted) throw new Error('aborted');
        stream.push({ type: 'start', partial: message });
        if (typeof response === 'string') {
          message.content = [{ type: 'text', text: response }];
          stream.push({ type: 'text_start', contentIndex: 0, partial: message });
          stream.push({ type: 'text_delta', contentIndex: 0, delta: response, partial: message });
          stream.push({ type: 'text_end', contentIndex: 0, content: response, partial: message });
        } else {
          message.content = [response];
          message.stopReason = 'toolUse';
        }
        stream.push({ type: 'done', reason: message.stopReason, message });
      } catch (error) {
        message.stopReason = options.signal?.aborted ? 'aborted' : 'error';
        message.errorMessage = error.message;
        stream.push({ type: 'error', reason: message.stopReason, error: message });
      }
    });
    return stream;
  };
}

async function fixture(t, respond = () => 'hello') {
  const root = await mkdtemp(join(tmpdir(), 'groupbot-sdk-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const contexts = [];
  const modelRuntime = await ModelRuntime.create({
    authPath: join(root, 'auth.json'), modelsPath: null,
    modelsStorePath: join(root, 'models-cache.json'), refreshOnCreate: false,
  });
  modelRuntime.registerProvider('groupbot-probe', {
    api: 'openai-completions', apiKey: 'offline-probe-only',
    baseUrl: 'http://127.0.0.1:1/never-called', streamSimple: provider(respond, contexts),
    models: [{ id: 'mock', name: 'Deterministic probe', reasoning: false, input: ['text'],
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
      contextWindow: 8192, maxTokens: 512 }],
  });
  const resourceLoader = {
    getExtensions: () => ({ extensions: [], errors: [], runtime: createExtensionRuntime() }),
    getSkills: () => ({ skills: [], diagnostics: [] }),
    getPrompts: () => ({ prompts: [], diagnostics: [] }),
    getThemes: () => ({ themes: [], diagnostics: [] }),
    getAgentsFiles: () => ({ agentsFiles: [] }),
    getSystemPrompt: () => 'GroupBot offline SDK verification.',
    getSystemPromptSource: () => undefined,
    getAppendSystemPrompt: () => [], getAppendSystemPromptSources: () => [],
    extendResources: () => {}, reload: async () => {},
  };
  const create = async (manager = SessionManager.create(root, join(root, 'sessions')), customTools = []) => {
    const { session } = await createAgentSession({
      cwd: root, agentDir: root, modelRuntime,
      model: modelRuntime.getModel('groupbot-probe', 'mock'), thinkingLevel: 'off',
      tools: customTools.map(tool => tool.name), customTools, resourceLoader,
      sessionManager: manager,
      settingsManager: SettingsManager.inMemory({ compaction: { enabled: false }, retry: { enabled: false } }),
    });
    t.after(() => session.dispose());
    return session;
  };
  return { root, contexts, create };
}

test('SDK embeds, streams, persists and restores incremental context and synthetic usage', { timeout: 15000 }, async t => {
  const f = await fixture(t);
  const session = await f.create();
  const events = [];
  session.subscribe(event => events.push(event));
  await session.prompt('first-message');
  assert.equal(session.getLastAssistantText(), 'hello');
  assert.ok(events.some(e => e.type === 'message_update' && e.assistantMessageEvent.type === 'text_delta'));
  assert.ok(events.some(e => e.type === 'agent_settled'));
  const completed = events.filter(e => e.type === 'message_end' && e.message.role === 'assistant');
  assert.equal(completed.length, 1);
  assert.equal(completed[0].message.usage.cacheRead, 3);
  const file = session.sessionFile;
  assert.ok(file);
  const entries = (await readFile(file, 'utf8')).trim().split('\n').map(JSON.parse);
  assert.equal(entries.filter(e => e.message?.role === 'assistant').length, 1);
  session.dispose();
  const restored = await f.create(SessionManager.open(file));
  await restored.prompt('second-message');
  const users = f.contexts.at(-1).messages.filter(m => m.role === 'user');
  assert.equal(users.length, 2);
  assert.match(JSON.stringify(users[0]), /first-message/);
  assert.match(JSON.stringify(users[1]), /second-message/);
  assert.equal(restored.sessionId, session.sessionId);
});

test('SDK invokes an explicit custom tool through the real agent loop', { timeout: 15000 }, async t => {
  const f = await fixture(t, context => context.messages.at(-1).role === 'toolResult'
    ? 'tool complete'
    : { type: 'toolCall', id: 'call-probe', name: 'group_state', arguments: { group: 'alpha' } });
  let calls = 0;
  const session = await f.create(undefined, [{
    name: 'group_state', label: 'Group state', description: 'Read synthetic group state',
    parameters: Type.Object({ group: Type.String() }),
    execute: async (_id, params) => {
      calls++;
      assert.equal(params.group, 'alpha');
      return { content: [{ type: 'text', text: 'ready' }], details: { source: 'mock' } };
    },
  }]);
  await session.prompt('read state');
  assert.equal(calls, 1);
  assert.equal(session.getLastAssistantText(), 'tool complete');
  assert.deepEqual(session.getActiveToolNames(), ['group_state']);
});

test('SDK cancels an active provider and rejects an ambiguous overlapping prompt', { timeout: 15000 }, async t => {
  let started;
  const ready = new Promise(resolve => { started = resolve; });
  const f = await fixture(t, (_context, signal) => new Promise((_resolve, reject) => {
    started();
    if (signal.aborted) reject(new Error('aborted'));
    else signal.addEventListener('abort', () => reject(new Error('aborted')), { once: true });
  }));
  const session = await f.create();
  const running = session.prompt('wait');
  await ready;
  await assert.rejects(session.prompt('overlap'), /streaming|running|steer/i);
  await session.abort();
  await running;
  assert.equal(session.isStreaming, false);
  assert.equal(session.messages.at(-1).stopReason, 'aborted');
});

test('separate SDK sessions do not share conversation context', { timeout: 15000 }, async t => {
  const f = await fixture(t);
  const a = await f.create();
  const b = await f.create();
  await Promise.all([a.prompt('secret-a'), b.prompt('secret-b')]);
  assert.notEqual(a.sessionId, b.sessionId);
  assert.doesNotMatch(JSON.stringify(a.messages), /secret-b/);
  assert.doesNotMatch(JSON.stringify(b.messages), /secret-a/);
});

test('explicit resource loader does not discover workspace extensions or instructions', { timeout: 15000 }, async t => {
  const f = await fixture(t);
  await mkdir(join(f.root, '.pi', 'extensions'), { recursive: true });
  await writeFile(join(f.root, '.pi', 'extensions', 'unexpected.ts'), 'throw new Error("UNTRUSTED_EXTENSION_EXECUTED");');
  await writeFile(join(f.root, 'AGENTS.md'), 'UNTRUSTED_CONTEXT_MARKER');
  const session = await f.create();
  await session.prompt('check loader');
  assert.deepEqual(session.getActiveToolNames(), []);
  assert.doesNotMatch(JSON.stringify(f.contexts), /UNTRUSTED_CONTEXT_MARKER/);
});

test('custom injection is queryable after persistence but SDK does not deduplicate batch IDs', { timeout: 15000 }, async t => {
  const f = await fixture(t);
  const session = await f.create();
  const message = { customType: 'groupbot-context', content: 'public-state-v1', display: false, details: { batchId: 'batch-1' } };
  await session.sendCustomMessage(message, { triggerTurn: false });
  // Setup/custom entries alone are not flushed until a conversational message exists.
  await assert.rejects(readFile(session.sessionFile, 'utf8'), { code: 'ENOENT' });
  await session.prompt('start');
  await session.sendCustomMessage(message, { triggerTurn: false });
  const entries = (await readFile(session.sessionFile, 'utf8')).trim().split('\n').map(JSON.parse);
  assert.equal(entries.filter(e => e.type === 'custom_message' && e.details?.batchId === 'batch-1').length, 2);
  // The bridge/Go cursor protocol, not Pi's customType/details, must enforce exactly-once injection.
});

test('persisted compaction rebuilds bounded context while retaining raw history', { timeout: 15000 }, async t => {
  const f = await fixture(t);
  const session = await f.create();
  await session.prompt('old-history-marker');
  await session.prompt('retained-message');
  const file = session.sessionFile;
  session.dispose();
  const manager = SessionManager.open(file);
  const retained = manager.getEntries().find(e => e.type === 'message' && e.message.role === 'user'
    && JSON.stringify(e.message.content).includes('retained-message'));
  assert.ok(retained);
  manager.appendCompaction('public-summary', retained.id, 100);
  const compacted = await f.create(manager);
  await compacted.prompt('after-compaction');
  const context = JSON.stringify(f.contexts.at(-1));
  assert.match(context, /public-summary/);
  assert.match(context, /retained-message/);
  assert.doesNotMatch(context, /old-history-marker/);
  assert.match(await readFile(file, 'utf8'), /old-history-marker/);
});
