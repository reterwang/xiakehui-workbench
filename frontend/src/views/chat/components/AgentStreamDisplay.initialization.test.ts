import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import ts from 'typescript'
import * as vue from 'vue'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as timeline from '../../../utils/agentTimelinePresentation'
import * as collaboration from '../../../utils/collaborationDisplay'
import * as finalAnswer from '../../../utils/finalAnswer'
import * as steer from '../../../utils/steerStreamFork'

// Compile the complete setup so immediate watchers run in the source order.
// Network, rendering and unrelated composables stay inert; timeline projection
// and Vue reactivity use their real implementations.
const inert: any = new Proxy(function () {}, {
  get(_, key) {
    if (key === Symbol.toPrimitive) return () => ''
    if (key === Symbol.iterator) return function* () {}
    if (key === 'then') return undefined
    if (key === '__esModule') return true
    return inert
  },
  apply: () => inert,
  construct: () => inert,
})
const { descriptor } = parse(readFileSync(new URL('./AgentStreamDisplay.vue', import.meta.url), 'utf8'))
const compiled = ts.transpileModule(compileScript(descriptor, { id: 'agent-initialization' }).content, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText

function setup(events: any[], completed = false) {
  const modules: Record<string, any> = {
    vue: { ...vue, inject: (_key: unknown, fallback: unknown) => fallback },
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    '@/utils/agentTimelinePresentation': timeline,
    '@/utils/collaborationDisplay': collaboration,
    '@/utils/finalAnswer': finalAnswer,
    '@/utils/steerStreamFork': steer,
    '@/composables/useChatStreamHandler': { isAwaitingInput: () => false },
    '@/composables/useChatScrollFollow': {
      chatReadingHistoryKey: Symbol('reading'),
      useDeferredTimelineCompletion: (value: unknown) => value,
    },
    '@/composables/useChatSandboxPanel': { useChatSandboxPanel: () => null },
    '@/composables/useChildAgentViewer': { useChildAgentViewer: () => vue.ref(null) },
    '@/composables/useTypewriter': { useTypewriter: (value: () => string) => ({ displayed: vue.computed(value) }) },
    '@/utils/skillArtifacts': { isCollectingSkillArtifacts: () => false },
    './hostApproval': { isHostApprovalEvent: () => false },
  }
  const exports: any = {}
  runInNewContext(compiled, {
    exports, require: (name: string) => modules[name] || inert,
    console, setTimeout, clearTimeout, setInterval, clearInterval,
    window: { addEventListener() {}, removeEventListener() {} },
    document: { addEventListener() {}, removeEventListener() {} },
  })
  const scope = vue.effectScope()
  const warn = console.warn
  console.warn = () => {} // Lifecycle hooks have no mounted DOM in this setup test.
  try {
    return scope.run(() => exports.default.setup(vue.shallowReactive({
      sessionId: 'session-fixture', ragMode: false,
      session: {
        id: 'message-fixture', content: completed ? 'Final result' : '',
        isAgentMode: true, is_completed: completed, agentEventStream: events,
      },
    }), { expose() {}, emit() {}, attrs: {}, slots: {} }))
  } finally {
    console.warn = warn
    scope.stop()
  }
}

const thought = { type: 'thinking', event_id: 'reasoning-1', content: 'Reasoning', thinking: false, done: true }
const tool = { type: 'tool_call', event_id: 'tool-event', tool_call_id: 'call-1', tool_name: 'read_document', pending: true }

test('empty and active-thinking sessions initialize', () => {
  assert.equal(setup([]).timelineEvents.value.length, 0)
  assert.equal(setup([{ ...thought, thinking: true, done: false }]).timelineEvents.value.length, 1)
})

test('restoring an unfinished session attaches finished reasoning before the immediate fold watcher', () => {
  const original = JSON.stringify([thought, tool])
  for (let mount = 0; mount < 2; mount++) {
    const state = setup([thought, tool])
    assert.equal(state.timelineEvents.value.length, 1)
    assert.equal(state.timelineEvents.value[0].tool_call_id, 'call-1')
    assert.equal(state.timelineEvents.value[0].reasoning.content, 'Reasoning')
    assert.equal(state.isEventExpanded('reasoning-1'), false)
    state.toggleEvent('reasoning-1')
    assert.equal(state.isEventExpanded('reasoning-1'), true)
    assert.equal(state.timelineEvents.value.length, 2)
    state.toggleEvent('reasoning-1')
    assert.equal(state.timelineEvents.value.length, 1)
  }
  assert.equal(JSON.stringify([thought, tool]), original)
})

test('completed history can project restored reasoning without an initialization error', () => {
  const state = setup([thought, { ...tool, pending: false }, { type: 'answer', content: 'Final result', done: true }], true)
  assert.equal(state.timelineEvents.value[0].type, 'answer')
  assert.equal(state.visibleIntermediateEvents.value[0].reasoning.content, 'Reasoning')
})
