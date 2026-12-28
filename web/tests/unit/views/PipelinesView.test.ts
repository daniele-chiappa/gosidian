import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import enUI from '@catalogs/ui.en.json'
import type { PipelineInfo, RunBrief } from '@/api/pipelines'

vi.mock('@/api/pipelines', async (orig) => ({
  ...(await orig<typeof import('@/api/pipelines')>()),
  listPipelines: vi.fn(),
  listPlugins: vi.fn(),
  listRuns: vi.fn(),
  getRun: vi.fn(),
  getQueue: vi.fn(),
  startRun: vi.fn(),
  resumeRun: vi.fn(),
  cancelRun: vi.fn(),
  getPipelineNodes: async () => ({ pipelines_enabled: true, nodes: [] }),
}))
// The drawing of an open run is plancia-diagrams' (IMP-169, F4): a stand-in
// that shows what it was given.
vi.mock('@/components/domain/diagramView', async () => {
  const { defineComponent, h } = await import('vue')
  return {
    findDiagramBlocks: (await import('plancia-diagrams')).findDiagramBlocks,
    PipelineView: defineComponent({
      props: { source: String, run: Object },
      setup: (p) => () => h('div', { class: 'stand-in', 'data-run': JSON.stringify(p.run) }, p.source),
    }),
  }
})
vi.mock('@/api/notes', () => ({
  getNote: vi.fn(async (path: string) => ({
    path,
    title: 'Copy',
    content: '# Copy\n\n```pipeline\nnodes:\n  - id: ask\n    use: wait.call\n```\n',
    etag: 'e1',
    size: 0,
    mod_time: '',
  })),
}))
// The window's job events, for a test to fire.
const sse = vi.hoisted(() => ({ job: () => {} }))
vi.mock('@/composables/useSSE', () => ({
  useSSE: () => ({
    on: vi.fn((topic: string, fn: () => void) => {
      if (topic === 'job') sse.job = fn
      return () => {}
    }),
  }),
}))
vi.mock('@/composables/useConfirm', () => ({ askText: vi.fn() }))
vi.mock('@/stores/access', () => ({
  useAccessStore: () => ({ load: vi.fn(), canWrite: (p: string) => p.startsWith('mine/') }),
}))
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ windows: [], open: vi.fn() }),
}))

import { getQueue, getRun, listPipelines, listPlugins, listRuns, resumeRun, startRun } from '@/api/pipelines'
import { getNote } from '@/api/notes'
import { askText } from '@/composables/useConfirm'
import PipelinesView from '@/views/PipelinesView.vue'

const i18n = () => createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })

const run = (over: Partial<RunBrief>): RunBrief => ({
  id: 'r1',
  pipeline: 'mine/pipelines/copy.md',
  project: 'mine',
  status: 'done',
  trigger: 'manual',
  actor: 'owner',
  created: '2026-10-10T10:00:00Z',
  ...over,
})

const pipelines: PipelineInfo[] = [
  { path: 'mine/pipelines/copy.md', title: 'Copy', project: 'mine', trigger: 'external', nodes: ['write (note.write)'] },
  { path: 'mine/pipelines/bad.md', title: 'Bad', project: 'mine', problem: 'unknown node type shell.run' },
  { path: 'theirs/pipelines/copy.md', title: 'Theirs', project: 'theirs', trigger: 'manual' },
]

describe('PipelinesView (IMP-166)', () => {
  // The drawing's module, and plancia-diagrams through the stand-in, load
  // here rather than on the first run a test opens. Twice, on a machine
  // under load (the CI of 4/12, the round's measures), the test that waits
  // for the drawing waited its 10 s for nothing; twelve whole runs did not
  // repeat it. That load was the one thing on its way it did not start
  // itself: now it is done before the tests, and a slow one fails here.
  beforeAll(async () => {
    await import('@/components/domain/diagramView')
  }, 60_000)

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.mocked(listPipelines).mockResolvedValue(pipelines)
    vi.mocked(listPlugins).mockResolvedValue([])
    vi.mocked(getQueue).mockResolvedValue({
      queued: 0, later: 0, running: 0, workers: 2, interactive_workers: 1, oldest_wait_seconds: 0, resources: [],
    })
    vi.mocked(listRuns).mockResolvedValue([
      run({ id: 'r1', status: 'waiting' }),
      run({ id: 'r2', status: 'failed', error: 'boom', pipeline: 'theirs/pipelines/copy.md', project: 'theirs' }),
    ])
    vi.mocked(getRun).mockResolvedValue({
      run: run({ id: 'r1', status: 'waiting' }),
      steps: [{ name: 'ask', use: 'wait.call', status: 'waiting' }, { name: 'write', status: 'pending', output: { path: 'x' } }],
    })
  })

  it('lists the pipelines with their problems and offers Start where the account writes', async () => {
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const rows = w.find('[data-pipelines]').findAll('li')
    expect(rows).toHaveLength(3)
    expect(rows[0]!.text()).toContain('write (note.write)')
    expect(rows[0]!.text()).toContain('Start')
    expect(rows[1]!.text()).toContain('unknown node type shell.run')
    expect(rows[1]!.text()).not.toContain('Start')
    expect(rows[2]!.text()).not.toContain('Start')
  })

  it('says why a commit pipeline does not start by itself, and keeps Start', async () => {
    vi.mocked(listPipelines).mockResolvedValue([
      { path: 'mine/pipelines/cut.md', title: 'Cut', project: 'mine', trigger: 'commit', nodes: ['cut (note.sections)'], notice: 'git sync is off' },
    ])
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const row = w.find('[data-pipelines]').find('li')
    expect(row.text()).toContain("the server's git sync is off")
    expect(row.text()).toContain('cut (note.sections)')
    expect(row.text()).toContain('Start')
  })

  it('says which pipeline would fail for a secret, and keeps Start', async () => {
    vi.mocked(listPipelines).mockResolvedValue([
      { path: 'mine/pipelines/call.md', title: 'Call', project: 'mine', nodes: ['get (http.request)'], secret_problem: 'node get: the project "mine" has no secret "api-key"' },
    ])
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const row = w.find('[data-pipelines]').find('li')
    expect(row.find('[data-secret-problem]').text()).toContain('has no secret "api-key"')
    expect(row.text()).toContain('get (http.request)')
    expect(row.text()).toContain('Start')
  })

  it('lists no plugins section without plugins, and the plugins with their state and the accept command', async () => {
    let w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    expect(w.find('[data-plugins]').exists()).toBe(false)
    vi.mocked(listPlugins).mockResolvedValue([
      { name: 'docling', status: 'ok', version: '1.0', sha: 'abcdef012345', nodes: [{ type: 'docling.convert' }] },
      { name: 'ocr', status: 'changed', version: '2.0', sha: '0123456789ab', nodes: [{ type: 'ocr.read' }] },
      { name: 'gone', status: 'down', nodes: [], error: 'connection refused' },
    ])
    w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const rows = w.find('[data-plugins]').findAll('li')
    expect(rows).toHaveLength(3)
    expect(rows[0]!.text()).toContain('running')
    expect(rows[0]!.text()).toContain('docling.convert')
    expect(rows[0]!.text()).not.toContain('gosidian plugin accept')
    expect(rows[1]!.text()).toContain('manifest changed')
    expect(rows[1]!.text()).toContain('gosidian plugin accept ocr 0123456789ab')
    expect(rows[2]!.text()).toContain('unreachable')
    expect(rows[2]!.text()).toContain('connection refused')
  })

  it('works without the list of plugins', async () => {
    vi.mocked(listPlugins).mockRejectedValue(new Error('404'))
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    expect(w.find('[data-pipelines]').exists()).toBe(true)
    expect(w.find('[data-plugins]').exists()).toBe(false)
  })

  it('shows runs with Resume and Cancel for a writer, and a run’s steps on click', async () => {
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const runs = w.find('[data-runs]').findAll(':scope > li')
    expect(runs[0]!.text()).toContain('waiting')
    expect(runs[0]!.text()).toContain('Resume')
    expect(runs[0]!.text()).toContain('Cancel')
    expect(runs[1]!.text()).toContain('boom')
    expect(runs[1]!.text()).not.toContain('Resume')
    await runs[0]!.find('button[aria-expanded]').trigger('click')
    await flushPromises()
    const steps = w.find('[data-steps]')
    expect(steps.text()).toContain('wait.call')
    expect(steps.text()).toContain('"path": "x"')
  })

  it('says which exit a choice took, and why the others’ steps were skipped (IMP-187)', async () => {
    vi.mocked(getRun).mockResolvedValue({
      run: run({ id: 'r1', status: 'done' }),
      steps: [
        { name: 'kind', use: 'choice', status: 'done', output: { exit: 'icons' } },
        { name: 'small', use: 'note.write', status: 'done' },
        { name: 'large', use: 'note.write', status: 'skipped', skip: { reason: 'exit', choice: 'kind', taken: 'icons', after: ['kind.photos'] } },
        { name: 'tail', use: 'note.write', status: 'skipped', skip: { reason: 'after', after: ['large'] } },
        { name: 'extra', use: 'note.write', status: 'skipped', skip: { reason: 'condition' } },
      ],
    })
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    await w.find('[data-runs] button[aria-expanded]').trigger('click')
    const notes = [
      'exit taken: icons',
      'kind took the exit icons, this node starts from kind.photos',
      'all it waits for was skipped: large',
      'its own condition (when or unless) skipped it',
    ]
    await vi.waitFor(() => expect(w.findAll('[data-step-note]').map((n) => n.text())).toEqual(notes), { timeout: 10000 })
    // The drawing says the same beside its nodes.
    await vi.waitFor(() => expect(w.find('.stand-in').exists()).toBe(true), { timeout: 10000 })
    const drawn = JSON.parse(w.find('.stand-in').attributes('data-run')!) as { steps: Record<string, { status: string; note?: string }> }
    expect(drawn.steps.large).toMatchObject({ status: 'skipped', note: notes[1] })
    expect(drawn.steps.small!.note).toBe('')
  })

  it("shows the steps of the run opened last, not those of the one before that came late", async () => {
    let releaseOld: (d: Awaited<ReturnType<typeof getRun>>) => void = () => {}
    vi.mocked(getRun)
      .mockReturnValueOnce(new Promise((r) => (releaseOld = r)))
      .mockResolvedValueOnce({ run: run({ id: 'r2', status: 'failed' }), steps: [{ name: 'second', use: 'b.step', status: 'failed' }] })
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const runs = w.find('[data-runs]').findAll(':scope > li')
    await runs[0]!.find('button[aria-expanded]').trigger('click')
    await runs[1]!.find('button[aria-expanded]').trigger('click')
    await flushPromises()
    releaseOld({ run: run({ id: 'r1', status: 'waiting' }), steps: [{ name: 'first', use: 'a.step', status: 'waiting' }] })
    await flushPromises()
    expect(w.find('[data-steps]').text()).toContain('b.step')
    expect(w.find('[data-steps]').text()).not.toContain('a.step')
  })

  it('reads the runs and the queue again on a job event, not the pipelines nor the plugins', async () => {
    vi.useFakeTimers()
    try {
      mount(PipelinesView, { global: { plugins: [i18n()] } })
      await vi.advanceTimersByTimeAsync(0)
      const counts = () => [listPipelines, listPlugins, listRuns, getQueue].map((f) => vi.mocked(f).mock.calls.length)
      const before = counts()
      sse.job()
      sse.job()
      await vi.advanceTimersByTimeAsync(400)
      expect(counts()).toEqual([before[0], before[1], before[2]! + 1, before[3]! + 1])
    } finally {
      vi.useRealTimers()
    }
  })

  it("keeps the runs of the filter chosen when a job event's reload lands after it", async () => {
    vi.useFakeTimers()
    try {
      const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
      await vi.advanceTimersByTimeAsync(0)
      let releaseOld: (r: RunBrief[]) => void = () => {}
      vi.mocked(listRuns)
        .mockReturnValueOnce(new Promise((r) => (releaseOld = r)))
        .mockResolvedValueOnce([run({ id: 'r9', status: 'failed', error: 'only the failed' })])
      sse.job()
      await vi.advanceTimersByTimeAsync(400)
      // The filter changes while the event's reload is on its way.
      const statusSelect = w.findAll('select').find((s) => s.find('option[value="failed"]').exists())!
      await statusSelect.setValue('failed')
      await vi.advanceTimersByTimeAsync(0)
      releaseOld([run({ id: 'r1', status: 'waiting' }), run({ id: 'r2', status: 'done' })])
      await vi.advanceTimersByTimeAsync(0)
      expect(w.find('[data-runs]').text()).toContain('only the failed')
      expect(w.find('[data-runs]').text()).not.toContain('r2')
    } finally {
      vi.useRealTimers()
    }
  })

  it('keeps what a job event read when an older reload lands after it', async () => {
    vi.useFakeTimers()
    try {
      const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
      await vi.advanceTimersByTimeAsync(0)
      // The reload reads the run while it runs, and waits for the pipelines.
      let releasePipelines: (p: PipelineInfo[]) => void = () => {}
      vi.mocked(listPipelines).mockReturnValueOnce(new Promise((r) => (releasePipelines = r)))
      vi.mocked(listRuns)
        .mockResolvedValueOnce([run({ id: 'r1', status: 'running' })])
        .mockResolvedValueOnce([run({ id: 'r1', status: 'done' })])
      await w.findAll('button').find((b) => b.text().includes('Refresh'))!.trigger('click')
      // It ends meanwhile: its last event, and no other comes after it.
      sse.job()
      await vi.advanceTimersByTimeAsync(400)
      expect(w.find('[data-runs]').text()).toContain('done')
      releasePipelines(pipelines)
      await vi.advanceTimersByTimeAsync(0)
      expect(w.find('[data-runs]').text()).toContain('done')
      expect(w.find('[data-runs]').text()).not.toContain('running')
    } finally {
      vi.useRealTimers()
    }
  })

  it('starts with the JSON input, and refuses an input that is not an object', async () => {
    vi.mocked(askText).mockResolvedValueOnce('[1]').mockResolvedValueOnce('{"name":"doc"}')
    vi.mocked(startRun).mockResolvedValue(run({ id: 'r3', status: 'queued' }))
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const start = () => w.find('[data-pipelines]').findAll('li')[0]!.find('button.bg-accent').trigger('click')
    await start()
    await flushPromises()
    expect(startRun).not.toHaveBeenCalled()
    expect(w.text()).toContain('The start data is a JSON object')
    await start()
    await flushPromises()
    expect(startRun).toHaveBeenCalledWith('mine/pipelines/copy.md', { name: 'doc' })
  })

  it("shows no steps of the run open before under a run just started", async () => {
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    await w.find('[data-runs]').find('button[aria-expanded]').trigger('click')
    await flushPromises()
    expect(w.find('[data-steps]').text()).toContain('wait.call')
    vi.mocked(askText).mockResolvedValueOnce('{}')
    vi.mocked(startRun).mockResolvedValue(run({ id: 'r3', status: 'queued' }))
    vi.mocked(listRuns).mockResolvedValue([run({ id: 'r3', status: 'queued' }), run({ id: 'r1', status: 'waiting' })])
    // The new run's steps are on their way.
    vi.mocked(getRun).mockReturnValueOnce(new Promise(() => {}))
    await w.find('[data-pipelines]').findAll('li')[0]!.find('button.bg-accent').trigger('click')
    await flushPromises()
    expect(w.find('[data-steps]').text()).toContain('r3')
    expect(w.find('[data-steps]').text()).not.toContain('wait.call')
  })

  it('shows the runs a reload read when the newer read of a job event fails', async () => {
    vi.useFakeTimers()
    try {
      let releasePipelines: (p: PipelineInfo[]) => void = () => {}
      vi.mocked(listPipelines).mockReturnValueOnce(new Promise((r) => (releasePipelines = r)))
      vi.mocked(listRuns).mockResolvedValueOnce([run({ id: 'r1', status: 'running' })]).mockRejectedValueOnce(new Error('down'))
      const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
      sse.job()
      await vi.advanceTimersByTimeAsync(400)
      releasePipelines(pipelines)
      await vi.advanceTimersByTimeAsync(0)
      expect(w.find('[data-runs]').text()).toContain('running')
    } finally {
      vi.useRealTimers()
    }
  })

  it('resumes a waiting run with the JSON data', async () => {
    vi.mocked(askText).mockResolvedValueOnce('{"ok":true}')
    vi.mocked(resumeRun).mockResolvedValue(run({ id: 'r1', status: 'running' }))
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const resume = w.find('[data-runs]').findAll('button').find((b) => b.text().includes('Resume'))!
    await resume.trigger('click')
    await flushPromises()
    expect(resumeRun).toHaveBeenCalledWith('r1', { ok: true })
  })

  it('draws the open run on its pipeline, and opens the pipeline in its editor', async () => {
    const openWindow = vi.fn()
    const w = mount(PipelinesView, { global: { plugins: [i18n()], provide: { openWindow } } })
    await flushPromises()
    await w.find('[data-runs]').find('button[aria-expanded]').trigger('click')
    await vi.waitFor(() => expect(w.find('[data-steps] .stand-in').exists()).toBe(true), { timeout: 10000 })
    expect(w.find('.stand-in').text()).toContain('use: wait.call')
    expect(JSON.parse(w.find('.stand-in').attributes('data-run')!)).toMatchObject({
      id: 'r1',
      status: 'waiting',
      steps: { ask: { status: 'waiting' } },
    })
    const edits = w.findAll('[data-pipeline-open-editor]')
    // Only where the account writes: the two pipelines of mine/.
    expect(edits).toHaveLength(2)
    await edits[0]!.trigger('click')
    expect(openWindow).toHaveBeenCalledWith({
      type: 'pipeline',
      key: 'pipeline:mine/pipelines/copy.md',
      title: 'Pipeline · copy',
      props: { path: 'mine/pipelines/copy.md' },
    })
  })

  it('draws a run opened on its pipeline as the note has it now', async () => {
    const block = (use: string) => ({ path: 'p.md', title: 'Copy', content: `\`\`\`pipeline\nnodes:\n  - id: ask\n    use: ${use}\n\`\`\`\n`, etag: 'e', size: 0, mod_time: '' })
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const toggle = () => w.find('[data-runs]').find('button[aria-expanded]').trigger('click')
    await toggle()
    await vi.waitFor(() => expect(w.find('.stand-in').text()).toContain('use: wait.call'), { timeout: 10000 })
    // The pipeline changes, and the run is opened again.
    await toggle()
    vi.mocked(getNote).mockResolvedValueOnce(block('wait.until'))
    await toggle()
    await vi.waitFor(() => expect(w.find('.stand-in').text()).toContain('use: wait.until'), { timeout: 2000 })
  })

  it("draws no run on another run's pipeline while its own is on its way", async () => {
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const runs = w.find('[data-runs]').findAll(':scope > li')
    await runs[0]!.find('button[aria-expanded]').trigger('click')
    await vi.waitFor(() => expect(w.find('.stand-in').exists()).toBe(true), { timeout: 10000 })
    vi.mocked(getRun).mockResolvedValueOnce({ run: run({ id: 'r2', pipeline: 'theirs/pipelines/copy.md', project: 'theirs' }), steps: [] })
    vi.mocked(getNote).mockReturnValueOnce(new Promise(() => {}))
    await runs[1]!.find('button[aria-expanded]').trigger('click')
    await flushPromises()
    expect(w.find('[data-steps]').text()).toContain('r2')
    expect(w.find('.stand-in').exists()).toBe(false)
  })

  it('shows the queue by resource and why a queued step waits (IMP-196)', async () => {
    vi.mocked(getQueue).mockResolvedValue({
      queued: 3, later: 1, running: 2, workers: 2, interactive_workers: 1, oldest_wait_seconds: 750,
      resources: [
        { resource: 'plugin:ocr', queued: 2, running: 1, limit: 1, oldest_wait_seconds: 750 },
        { resource: 'llm:default', queued: 1, running: 1, limit: 0, oldest_wait_seconds: 20 },
      ],
    })
    vi.mocked(getRun).mockResolvedValue({
      run: run({ id: 'r1', status: 'running' }),
      steps: [
        { name: 'read', status: 'done' },
        { name: 'ocr', use: 'ocr.run', status: 'queued', resources: ['plugin:ocr'], queue: { ahead: 1, blocked_by: 'plugin:ocr', running: 1, limit: 1 } },
        { name: 'sum', use: 'llm.chat', status: 'queued', queue: { ahead: 3 } },
      ],
    })
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    expect(w.get('[data-queue-total]').text()).toContain('3 steps queued, 2 running on 2 workers')
    expect(w.get('[data-queue-total]').text()).toContain('longest wait 13 min')
    const rows = w.findAll('[data-queue] li')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.text()).toContain('plugin ocr')
    expect(rows[0]!.text()).toContain('1 of 1 running')
    expect(rows[0]!.text()).toContain('2 queued')
    expect(rows[1]!.text()).toContain('model default')
    expect(rows[1]!.text()).toContain('1 running, no limit')
    await w.get('[data-runs] button').trigger('click')
    await flushPromises()
    const reasons = w.findAll('[data-step-queue]').map((e) => e.text())
    expect(reasons).toEqual(['waits for a place in plugin ocr (1 of 1 taken)', 'queued, 3 steps before it'])
  })

  it.each([
    [3599, '1 h'],
    [7170, '2 h'],
    [11_100, '3 h 5 min'],
    [59.6, '1 min'],
  ])('says a wait of %d seconds as %s', async (seconds, text) => {
    vi.mocked(getQueue).mockResolvedValue({
      queued: 1, later: 0, running: 1, workers: 2, interactive_workers: 1, oldest_wait_seconds: seconds, resources: [],
    })
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    expect(w.get('[data-queue-total]').text()).toMatch(new RegExp(`longest wait ${text}$`))
  })

  it('hides the queue when nothing waits or runs', async () => {
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    expect(w.find('[data-queue-total]').exists()).toBe(false)
  })

  it('names a category beside its pipeline, says when it has no rules, and marks a low run (IMP-196)', async () => {
    vi.mocked(listPipelines).mockResolvedValue([
      { path: 'mine/pipelines/cut.md', title: 'Cut', project: 'mine', trigger: 'manual', category: 'taglio', category_rules: true },
      { path: 'mine/pipelines/odd.md', title: 'Odd', project: 'mine', trigger: 'manual', category: 'strana', category_rules: false },
      { path: 'mine/pipelines/plain.md', title: 'Plain', project: 'mine', trigger: 'manual', category: 'default' },
    ])
    vi.mocked(listRuns).mockResolvedValue([run({ id: 'r9', status: 'queued', low: true, category: 'taglio' })])
    vi.mocked(getQueue).mockResolvedValue({
      queued: 1, later: 0, running: 0, workers: 2, interactive_workers: 1, oldest_wait_seconds: 5,
      resources: [{ resource: 'cat:taglio', queued: 1, running: 0, limit: 1, oldest_wait_seconds: 5 }],
    })
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    expect(w.findAll('[data-pipeline-category]').map((e) => e.text())).toEqual(['category taglio', 'category strana'])
    expect(w.findAll('[data-category-no-rules]')).toHaveLength(1)
    expect(w.get('[data-category-no-rules]').text()).toContain('no rules for the category strana')
    expect(w.find('[data-run-low]').exists()).toBe(true)
    expect(w.get('[data-queue] li').text()).toContain('category taglio')
  })

  it('names the places of a team of agents and of every team (IMP-195)', async () => {
    vi.mocked(getQueue).mockResolvedValue({
      queued: 2, later: 0, running: 1, workers: 2, interactive_workers: 1, oldest_wait_seconds: 5,
      resources: [
        { resource: 'team:mine/squadra', queued: 1, running: 1, limit: 1, oldest_wait_seconds: 5 },
        { resource: 'agents', queued: 1, running: 1, limit: 4, oldest_wait_seconds: 5 },
      ],
    })
    const w = mount(PipelinesView, { global: { plugins: [i18n()] } })
    await flushPromises()
    const items = w.findAll('[data-queue] li').map((e) => e.text())
    expect(items[0]).toContain('team mine/squadra')
    expect(items[1]).toContain('agents of every team')
  })
})
