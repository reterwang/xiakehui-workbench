import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'
import * as vue from 'vue'
import * as finalContent from '../utils/finalArtifactContent.ts'
import { isAgentAnswerUnavailable } from '../utils/finalAnswer.ts'
import * as history from '../utils/rag-pipeline-history.ts'
import * as timestamps from '../utils/messageTimestamp.ts'
import * as steering from '../utils/steerStreamFork.ts'
import * as dataChange from '../utils/assistantDataChange.ts'
import * as thinkBlocks from '../utils/thinkBlocks.ts'
import * as hostApproval from '../views/chat/components/hostApproval.ts'
import { useProtectedImageRecovery } from './useProtectedImageRecovery.ts'
import { clearProtectedFileFailureCache, hydrateProtectedFileImages } from '../utils/security.ts'
import { setDefaultProtectedFileAccess } from '../utils/protectedFileAccess.ts'
import type { ChatMessage, useChatStreamHandler as StreamHandler } from './useChatStreamHandler.ts'

// Load the entire production SSE handler, not a sliced switch branch. Only
// useI18n needs a setup-context stub; every state transition/helper is real.
const source = readFileSync(new URL('./useChatStreamHandler.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText
const modules: Record<string, unknown> = {
  vue, 'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
  '@/utils/finalArtifactContent': finalContent,
  '@/utils/rag-pipeline-history': history,
  '@/utils/messageTimestamp': timestamps,
  '@/utils/steerStreamFork': steering,
  '@/utils/assistantDataChange': dataChange,
  '@/utils/thinkBlocks': thinkBlocks,
  '@/views/chat/components/hostApproval': hostApproval,
}
const exports: { useChatStreamHandler?: typeof StreamHandler } = {}
vm.runInNewContext(compiled, {
  exports, console,
  require: (id: string) => {
    assert.ok(id in modules, `unexpected import ${id}`)
    return modules[id]
  },
})
const useChatStreamHandler = exports.useChatStreamHandler!

for (const reload of [false, true]) {
  test(`a selected Zloop query shows one call ${reload ? 'after switching back' : 'before Zloop replies'}`, async () => {
    const messagesList = vue.reactive<ChatMessage[]>([])
    const handler = useChatStreamHandler({
      messagesList, loading: vue.ref(true), isReplying: vue.ref(true), fullContent: vue.ref(''),
      currentAssistantMessageId: vue.ref(reload ? 'assistant' : ''),
      isAgentStreamSession: () => false, preserveIncompleteStreamReactive: true, scrollToBottom() {},
    })
    const row = { id: 'assistant', role: 'assistant', request_id: 'request', is_completed: false, content: '' }
    if (reload) await handler.handleMsgList([{ ...row }])
    const call = { tool_call_id: 'ragpipe-zloop-business-assistant', tool_name: 'zloop', arguments: { business_id: '163' } }
    const send = (response_type: string, data: ChatMessage, content = '') => handler.processStreamChunk({
      id: 'request', assistant_message_id: 'assistant', response_type, data, content,
    })
    send('agent_query', { zloop_business_call: call })
    const message = messagesList[0]
    assert.equal(message?.isRagMode, false, 'the acknowledged query, not the composer mode, selects the timeline')
    const toolEvents = () => (message.agentEventStream as ChatMessage[]).filter(event => event.type === 'tool_call')
    assert.equal(toolEvents().length, 1)
    assert.equal(toolEvents()[0]?.pending, true)
    assert.equal(toolEvents()[0]?.success, undefined)
    send('tool_call', call)
    send('tool_call', call)
    assert.equal(toolEvents().length, 1)
    const pending = vue.computed(() => toolEvents()[0]?.pending)
    assert.equal(pending.value, true)
    send('tool_result', { ...call, success: !reload, ...(reload ? { error: '需要重新授权' } : {}) })
    assert.equal(pending.value, false, 'the restored timeline reacts to the result')
    assert.equal(toolEvents()[0]?.success, !reload)
    if (!reload) send('answer', { event_id: 'answer', done: true }, '样例：6 台')
    send('tool_call', call)
    assert.equal(pending.value, false, 'a replayed call must not reopen a settled one')
    send('complete', reload ? { run_state: 'answer_failed' } : {})
    assert.equal(messagesList.length, 1)
    assert.equal(message.is_completed, true)
    assert.equal(message.content, reload ? '' : '样例：6 台')

    messagesList.splice(0)
    await handler.handleMsgList([{
      ...row, is_completed: true, content: reload ? '' : '样例：6 台',
      run_state: reload ? 'answer_failed' : '', agent_steps: [{ tool_calls: [{
        id: call.tool_call_id, name: 'zloop', args: call.arguments,
        result: { success: !reload, ...(reload ? { error: '需要重新授权' } : {}) },
      }] }],
    }])
    assert.equal(messagesList[0]?.isRagMode, false)
    const restored = (messagesList[0]?.agentEventStream as ChatMessage[]).filter(event => event.type === 'tool_call')
    assert.equal(restored.length, 1)
    assert.equal(restored[0]?.success, !reload)
  })
}

function setup(t: TestContext, mode: 'ordinary' | 'quick-timeline' | 'agent') {
  const effects = vue.effectScope()
  const oldWindow = (globalThis as any).window
  const oldFetch = globalThis.fetch
  ;(globalThis as any).window = { location: { origin: 'http://localhost' }, addEventListener() {} }
  clearProtectedFileFailureCache()
  t.after(() => {
    effects.stop()
    globalThis.fetch = oldFetch
    ;(globalThis as any).window = oldWindow
    setDefaultProtectedFileAccess(null)
    clearProtectedFileFailureCache()
  })
  const source = `local://2/exports/${mode}-${encodeURIComponent(t.name)}.png`
  const attrs: Record<string, string> = { src: source }
  const hint = {
    isConnected: false,
    setAttribute() {},
    remove() { this.isConnected = false },
  }
  const img = {
    dataset: {} as Record<string, string>, style: { display: '' },
    ownerDocument: { createElement: () => hint },
    after(node: typeof hint) { node.isConnected = true },
    get src() { return attrs.src }, set src(value: string) { attrs.src = value },
    getAttribute: (key: string) => attrs[key] || '',
    setAttribute: (key: string, value: string) => { attrs[key] = value },
    removeAttribute: (key: string) => { delete attrs[key] },
  }
  const root = { querySelectorAll: () => [img] } as unknown as ParentNode
  const message = vue.reactive<Record<string, any>>({
    id: 'assistant', assistant_message_id: 'assistant', request_id: 'request', role: 'assistant',
    content: '', is_completed: false, isAgentMode: mode !== 'ordinary',
  })
  const messagesList = vue.reactive([message])
  const loading = vue.ref(true), isReplying = vue.ref(true)
  const currentAssistantMessageId = vue.ref('assistant'), fullContent = vue.ref('')
  const replies: string[] = [], turns: unknown[] = [], errors: string[] = []
  const handler = useChatStreamHandler({
    messagesList, loading, isReplying, currentAssistantMessageId, fullContent,
    isAgentStreamSession: () => mode === 'agent', scrollToBottom() {},
    onReplyComplete: content => replies.push(content), onTurnComplete: message => turns.push(message),
    onError: error => errors.push(error),
  })
  const access = () => ({ mode: 'message' as const, sessionId: 'session', messageId: String(message.assistant_message_id) })
  const revealed = vue.ref(Number.MAX_SAFE_INTEGER)
  const ready = vue.computed(() => Boolean(message.is_completed) && !message.persistence_error
    && revealed.value >= message.content.length)
  effects.run(() => useProtectedImageRecovery(() => root, access, () => ready.value))
  let persisted = false
  const requests: Array<{ url: string; headers: unknown }> = []
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), headers: init?.headers })
    // Immediate body decoding makes flushing Vue/microtasks deterministic.
    return {
      ok: persisted, status: persisted ? 200 : 403,
      headers: new Headers(), blob: async () => new Blob(['png'], { type: 'image/png' }),
    } as Response
  }
  const answer = `![host image](${source})`
  const send = (response_type: string, content = '', done = false, data: Record<string, unknown> = {}) => {
    handler.processStreamChunk({ id: 'request', response_type, content, done, data })
  }
  return {
    message, loading, isReplying, currentAssistantMessageId, replies, turns, errors, img, requests, answer, send, revealed,
    messagesList, loadHistory: handler.handleMsgList,
    persist: () => { persisted = true },
    render: () => hydrateProtectedFileImages(root, access()),
    flush: async () => {
      await vue.nextTick()
      await vue.nextTick()
      await new Promise(resolve => setImmediate(resolve))
    },
  }
}

for (const mode of ['ordinary', 'quick-timeline', 'agent'] as const) {
  test(`${mode}: answer.done → persistence → complete retries the image exactly once`, async t => {
    const h = setup(t, mode)
    h.send('answer', h.answer, false, { event_id: 'answer' })
    await h.render() // Actual streaming render before authorization evidence is saved.
    assert.equal(h.requests.length, 1)
    h.send('answer', '', true, { event_id: 'answer', done: true })
    await h.flush() // Arbitrarily slow checkpoint/artifact collection can run here.
    assert.equal(h.message.is_completed, false)
    assert.equal(h.isReplying.value, true)
    assert.equal(h.currentAssistantMessageId.value, 'assistant')
    assert.equal(h.replies.length, 0)
    assert.equal(h.turns.length, 0)
    assert.equal(h.requests.length, 1, 'answer.done must not trigger the final retry')
    h.persist()
    h.send('complete', '', true, { final_content: h.answer, artifacts: [{ file_name: 'chart.png' }] })
    await h.flush()
    assert.match(h.img.src, /^blob:/)
    assert.equal(h.requests.length, 2, 'completion bypasses the earlier 403 cooldown')
    assert.equal(h.message.content, h.answer)
    assert.equal(h.message.is_completed, true)
    assert.equal(h.isReplying.value, false)
    assert.equal(h.replies.length, 1)
    assert.equal(h.turns.length, 1)
    assert.equal(h.message.artifacts[0].file_name, 'chart.png')
  })

  test(`${mode}: persistence failure preserves the streamed answer and timeline`, async t => {
    const h = setup(t, mode)
    h.send('answer', h.answer, false, { event_id: 'answer' })
    h.send('answer', '', true, { event_id: 'answer', done: true })
    const timeline = JSON.stringify(h.message.agentEventStream)
    h.send('error', 'Failed to save assistant message', true, { stage: 'message_persistence' })
    await h.flush()
    assert.equal(h.message.content, h.answer)
    assert.equal(JSON.stringify(h.message.agentEventStream), timeline)
    assert.equal(h.message.persistence_error, 'Failed to save assistant message')
    assert.equal(h.message.is_completed, true)
    assert.equal(h.isReplying.value, false)
    assert.deepEqual(h.errors, ['Failed to save assistant message'])
    assert.equal(h.turns.length, 0, 'unsaved output must not start follow-up requests')
    assert.equal(h.requests.length, 0, 'a persistence error must not trigger a completion retry')
  })
}

test('a live host approval reaches the composer while the tool is still running', async t => {
  const h = setup(t, 'agent')
  hostApproval.clearComposerApproval()
  h.send('tool_call', '', false, { tool_call_id: 'call-1', tool_name: 'shell_exec', arguments: { command: 'rm a.txt' } })
  h.send('tool_approval_required', 'MCP tool requires human approval', true, {
    pending_id: 'pending-1', kind: 'host_command', tool_call_id: 'call-1',
    host: { reason: 'delete', command: 'rm a.txt', allow_session: true },
  })
  await h.flush()
  assert.equal(hostApproval.pendingComposerApprovals.value[0]?.pending_id, 'pending-1')
  h.send('tool_approval_required', 'MCP tool requires human approval', true, {
    pending_id: 'pending-2', kind: 'host_command', tool_call_id: 'call-2',
    host: { reason: 'delete', command: 'rm b.txt', allow_session: true },
  })
  await h.flush()
  assert.deepEqual(hostApproval.pendingComposerApprovals.value.map((item) => item.pending_id), ['pending-1', 'pending-2'])
  h.send('tool_approval_resolved', '', true, { pending_id: 'pending-1', approved: true, scope: 'once' })
  await h.flush()
  assert.deepEqual(hostApproval.pendingComposerApprovals.value.map((item) => item.pending_id), ['pending-2'])
})

test('agent completion preserves a failed answer state after a transient error event', async t => {
  const h = setup(t, 'agent')
  h.send('thinking', 'Checking sources')
  h.send('error', 'No answer text from the model', true, { stage: 'agent_execution' })
  h.send('complete', '', true, { final_content: '', run_state: 'answer_failed' })
  await h.flush()
  assert.equal(h.message.is_completed, true)
  assert.equal(h.message.run_state, 'answer_failed')
  assert.equal(h.isReplying.value, false)
})

test('loading agent history distinguishes an empty answer from stopping or awaiting input', async t => {
  const h = setup(t, 'agent')
  const cases = [
    { id: 'legacy-empty', unavailable: true },
    { id: 'failed', state: 'answer_failed', unavailable: true },
    { id: 'stopped', state: 'stopped', unavailable: false },
    { id: 'awaiting', state: 'awaiting_input', unavailable: false },
    { id: 'answered', content: 'Here is the answer.', unavailable: false },
  ]
  await h.loadHistory(cases.map(({ id, state, content }) => ({
    id, role: 'assistant', is_completed: true, run_state: state,
    content: content || '', agent_steps: [{ iteration: 0, reasoning_content: 'Checking sources' }],
  })))
  for (const entry of cases) {
    const message = h.messagesList.find(row => row.id === entry.id)
    assert.ok(message, entry.id)
    const events = message.agentEventStream as ChatMessage[]
    assert.equal(isAgentAnswerUnavailable(message), entry.unavailable, entry.id)
    assert.equal(events.some(event => event.type === 'stop'), entry.state === 'stopped', entry.id)
    assert.equal(events.find(event => event.type === 'answer')?.content, entry.content, entry.id)
  }
})

test('ordinary completion waits for the buffered typewriter before recovering images', async t => {
  const h = setup(t, 'ordinary')
  h.revealed.value = 0
  h.send('answer', h.answer)
  await h.render()
  h.send('answer', '', true)
  h.persist()
  h.send('complete', '', true, { final_content: h.answer })
  await h.flush()
  assert.equal(h.requests.length, 1)
  h.revealed.value = h.answer.length
  await h.flush()
  assert.equal(h.requests.length, 2)
  assert.match(h.img.src, /^blob:/)
})

test('corrected message IDs reauthorize images without requiring completion', async t => {
  const h = setup(t, 'ordinary')
  h.send('answer', h.answer)
  await h.render()
  h.persist()
  h.message.assistant_message_id = 'corrected'
  await h.flush()
  assert.equal(h.requests.length, 2)
  assert.ok(h.requests[1].url.startsWith('/api/v1/sessions/session/messages/corrected/files?'))
  assert.match(h.img.src, /^blob:/)
})

test('completion retries preserve the embed authentication plane', async t => {
  const h = setup(t, 'ordinary')
  setDefaultProtectedFileAccess({ mode: 'embed', channelId: 'channel', token: 'embed-token' })
  h.send('answer', h.answer)
  await h.render()
  h.send('answer', '', true)
  h.persist()
  h.send('complete', '', true, { final_content: h.answer })
  await h.flush()
  assert.equal(h.requests.length, 2)
  assert.ok(h.requests.every(request => request.url.startsWith('/api/v1/embed/channel/files?')))
  assert.deepEqual(h.requests[1].headers, { Authorization: 'Embed embed-token' })
  assert.match(h.img.src, /^blob:/)
})
