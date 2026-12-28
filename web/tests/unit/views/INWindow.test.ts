import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import enUI from '@catalogs/ui.en.json'
import type { INFile, INListing } from '@/api/in'

const sseListeners = vi.hoisted(() => new Map<string, (p: Record<string, unknown>) => void>())

vi.mock('@/api/in', async (orig) => ({
  ...(await orig<typeof import('@/api/in')>()),
  listIN: vi.fn(),
  moveIN: vi.fn(),
  setINStatus: vi.fn(),
  deleteIN: vi.fn(),
  runIN: vi.fn(),
  scanIN: vi.fn(),
}))
vi.mock('@/api/pipelines', async (orig) => ({
  ...(await orig<typeof import('@/api/pipelines')>()),
  listPipelines: vi.fn(),
}))
vi.mock('@/api/folders', () => ({ exportFolder: vi.fn(async () => {}) }))
// No upload left open by an earlier visit (IMP-172 phase 5).
vi.mock('@/api/inUpload', async (orig) => ({
  ...(await orig<typeof import('@/api/inUpload')>()),
  listUploads: vi.fn(async () => []),
}))
vi.mock('@/composables/useSSE', () => ({
  useSSE: () => ({ on: (topic: string, fn: (p: Record<string, unknown>) => void) => (sseListeners.set(topic, fn), () => {}) }),
}))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))
vi.mock('@/stores/access', () => ({
  useAccessStore: () => ({ canWrite: (p: string) => p.startsWith('p/'), trash: true }),
}))
vi.mock('@/stores/tree', () => ({ useTreeStore: () => ({ refresh: vi.fn() }) }))
vi.mock('plancia', async (orig) => ({
  ...(await orig<typeof import('plancia')>()),
  useWindowsStore: () => ({ windows: [], open: vi.fn() }),
}))

import { deleteIN, listIN, moveIN, runIN, scanIN, setINStatus, type INSource } from '@/api/in'
import { listPipelines } from '@/api/pipelines'
import { confirmAction } from '@/composables/useConfirm'
import { useUIStore } from '@/stores/ui'
import INWindow from '@/views/INWindow.vue'

const i18n = () => createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })

const file = (path: string, over: Partial<INFile> = {}): INFile => {
  const name = path.split('/').pop()!
  return {
    project: 'p', path, name, stem: name.replace(/\.[^.]*$/, ''), ext: name.split('.').pop()!, dir: '',
    size: 1024, modified: '2026-10-11T10:00:00Z', status: 'new', source: 'local',
    first_seen: '2026-10-11T10:00:00Z', updated: '2026-10-11T10:00:00Z', ...over,
  }
}

const listing = (over: Partial<INListing> = {}): INListing => ({
  project: 'p', root: 'p/IN', dir: '', next: '', track_in_git: false, sources: [],
  counts: { files: 3, bytes: 3072, new: 2, working: 1, errors: 0 },
  folders: [{ path: 'fatture', files: 2, bytes: 2048, new: 1 }],
  files: [file('p/IN/a.pdf'), file('p/IN/b.xml', { status: 'working', run: 'abcdef1234' })],
  ...over,
})

async function mountWindow() {
  const w = mount(INWindow, { props: { project: 'p' }, global: { plugins: [i18n()] } })
  await flushPromises()
  return w
}

describe('INWindow (IMP-172)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    useUIStore().pipelinesEnabled = true
    sseListeners.clear()
    vi.mocked(listIN).mockReset().mockResolvedValue(listing())
    vi.mocked(listPipelines).mockResolvedValue([
      { path: 'p/pipelines/lot.md', title: 'Lot', project: 'p', trigger: 'in' },
      { path: 'p/pipelines/bad.md', title: 'Bad', project: 'p', problem: 'no' },
    ])
    vi.mocked(moveIN).mockReset().mockResolvedValue({ path: 'p/IN/done/a.pdf', from: 'p/IN/a.pdf' })
    vi.mocked(deleteIN).mockReset().mockResolvedValue({ removed: ['p/IN/a.pdf'], trash: true })
    vi.mocked(runIN).mockReset().mockResolvedValue({
      runs: [{ id: 'run1', pipeline: 'p/pipelines/lot.md', project: 'p', status: 'queued', trigger: 'manual', actor: 'o', created: '' }],
      skipped: [{ path: 'p/IN/b.xml', reason: 'kinds', value: 'pdf', why: 'not of the kinds pdf' }],
    })
    vi.mocked(setINStatus).mockReset().mockResolvedValue()
    vi.mocked(scanIN).mockReset().mockResolvedValue()
  })

  it('shows a folder at a time: its subfolders, its files with their status and run', async () => {
    const w = await mountWindow()
    expect(w.find('[data-in-counts]').text()).toContain('3 files')
    expect(w.find('[data-in-folder="fatture"]').exists()).toBe(true)
    expect(w.findAll('[data-in-file]').map((r) => r.attributes('data-in-file'))).toEqual(['p/IN/a.pdf', 'p/IN/b.xml'])
    expect(w.find('[data-in-file="p/IN/b.xml"] [data-in-status]').text()).toBe('in progress')
    expect(w.find('[data-in-file="p/IN/b.xml"]').text()).toContain('abcdef12')
    expect(w.find('[data-in-file="p/IN/a.pdf"] a[download]').attributes('href')).toBe('/vault-files/p/IN/a.pdf')

    vi.mocked(listIN).mockResolvedValueOnce(listing({ dir: 'fatture', folders: [], files: [file('p/IN/fatture/c.pdf', { dir: 'fatture' })] }))
    await w.find('[data-in-folder="fatture"] [data-in-open]').trigger('click')
    await flushPromises()
    expect(vi.mocked(listIN).mock.calls.at(-1)).toEqual(['p', expect.objectContaining({ dir: 'fatture', recursive: false })])
    expect(w.findAll('[data-in-crumb]').map((c) => c.text())).toEqual(['IN', 'fatture'])
  })

  it('says why a file or a folder cannot be read, and offers no download of it', async () => {
    vi.mocked(listIN).mockReset().mockResolvedValue(listing({
      files: [
        file('p/IN/a.pdf'),
        file('p/IN/b.pdf', { status: 'error', error: 'permission denied' }),
        file('p/IN/c.pdf', { status: 'error', error: 'stale NFS file handle' }),
        file('p/IN/shut', { status: 'error', error: 'folder: input/output error', size: -1 }),
      ],
    }))
    const w = await mountWindow()
    const why = (p: string) => w.find(`[data-in-unread="p/IN/${p}"]`)
    await vi.waitFor(() => expect(why('b.pdf').text()).toContain('cannot read it: permission denied.'))
    const row = (p: string) => w.find(`[data-in-file="p/IN/${p}"]`)
    expect(why('c.pdf').text()).toContain('cannot read it: stale NFS file handle.')
    expect(why('shut').text()).toContain('cannot open this folder: the disk gave a read error.')
    expect(why('a.pdf').exists()).toBe(false)
    expect(row('b.pdf').find('a[download]').exists()).toBe(false)
    expect(row('a.pdf').find('a[download]').exists()).toBe(true)
  })

  it("leaves the next page of a folder out of the folder opened meanwhile", async () => {
    vi.mocked(listIN).mockReset().mockResolvedValueOnce(listing({ next: 'cursor2' }))
    const w = await mountWindow()
    let releasePage: (l: INListing) => void = () => {}
    vi.mocked(listIN)
      .mockReturnValueOnce(new Promise((r) => (releasePage = r)))
      .mockResolvedValue(listing({ dir: 'fatture', folders: [], files: [file('p/IN/fatture/c.pdf', { dir: 'fatture' })] }))
    await w.find('[data-in-more]').trigger('click')
    await w.find('[data-in-folder="fatture"] [data-in-open]').trigger('click')
    await flushPromises()
    releasePage(listing({ files: [file('p/IN/z.pdf')] }))
    await flushPromises()
    expect(w.findAll('[data-in-file]').map((r) => r.attributes('data-in-file'))).toEqual(['p/IN/fatture/c.pdf'])
  })

  it('asks the new search, not the next page of the old list, when More comes during the typing', async () => {
    vi.useFakeTimers()
    try {
      vi.mocked(listIN).mockReset().mockResolvedValue(listing({ next: 'cursor2' }))
      const w = await mountWindow()
      await w.find('[data-in-search]').setValue('fat')
      await w.find('[data-in-more]').trigger('click')
      await vi.advanceTimersByTimeAsync(0)
      expect(vi.mocked(listIN).mock.calls.at(-1)).toEqual(['p', expect.objectContaining({ match: '*fat*', cursor: '' })])
      await vi.advanceTimersByTimeAsync(300)
      expect(vi.mocked(listIN).mock.calls.filter((c) => c[1]?.cursor === 'cursor2')).toHaveLength(0)
    } finally {
      vi.useRealTimers()
    }
  })

  it('searches under the folder, after a pause in the typing', async () => {
    vi.useFakeTimers()
    try {
      const w = await mountWindow()
      const calls = vi.mocked(listIN).mock.calls.length
      for (const q of ['f', 'fa', 'fat', 'fatt']) await w.find('[data-in-search]').setValue(q)
      await vi.advanceTimersByTimeAsync(300)
      expect(vi.mocked(listIN).mock.calls.length).toBe(calls + 1)
      expect(vi.mocked(listIN).mock.calls.at(-1)).toEqual(['p', expect.objectContaining({ recursive: true, match: '*fatt*' })])
    } finally {
      vi.useRealTimers()
    }
  })

  it('asks a folder gone back to with a status filter on once', async () => {
    vi.useFakeTimers()
    try {
      const w = await mountWindow()
      await w.find('[data-in-status-filter]').setValue('new')
      await vi.advanceTimersByTimeAsync(300)
      const calls = vi.mocked(listIN).mock.calls.length
      // Back to IN from its crumb: the filter is emptied with it.
      await w.find('[data-in-crumb] button, button[data-in-crumb]').trigger('click')
      await vi.advanceTimersByTimeAsync(300)
      expect(vi.mocked(listIN).mock.calls.length).toBe(calls + 1)
    } finally {
      vi.useRealTimers()
    }
  })

  it('moves, sets aside, deletes and starts a pipeline on the files chosen', async () => {
    const w = await mountWindow()
    expect(w.find('[data-in-actions]').exists()).toBe(false)
    await w.find('[data-in-file="p/IN/a.pdf"] [data-in-select]').setValue(true)
    expect(w.find('[data-in-actions]').exists()).toBe(true)

    await w.find('[data-in-move-target]').setValue('done')
    await w.find('[data-in-action="move"]').trigger('click')
    await flushPromises()
    expect(moveIN).toHaveBeenCalledWith('p', 'p/IN/a.pdf', 'done/')

    await w.find('[data-in-file="p/IN/a.pdf"] [data-in-select]').setValue(true)
    await w.find('[data-in-action="ignore"]').trigger('click')
    await flushPromises()
    expect(setINStatus).toHaveBeenCalledWith('p', ['p/IN/a.pdf'], 'ignored')

    // Only the pipelines the server would run are offered.
    expect(w.findAll('[data-in-pipeline] option').map((o) => o.text())).toEqual(['Choose a pipeline…', 'Lot'])
    await w.find('[data-in-pipeline]').setValue('p/pipelines/lot.md')
    await w.find('[data-in-action="run"]').trigger('click')
    await flushPromises()
    expect(runIN).toHaveBeenCalledWith('p', 'p/pipelines/lot.md', ['p/IN/a.pdf'])
    expect(w.find('[data-in-message]').text()).toContain('run1')
    expect(w.find('[data-in-message]').text()).toContain('b.xml skipped: the pipeline takes pdf only.')

    await w.find('[data-in-action="delete"]').trigger('click')
    await flushPromises()
    expect(confirmAction).toHaveBeenCalled()
    expect(deleteIN).toHaveBeenCalledWith('p', ['p/IN/a.pdf'])
  })

  it('reloads when its IN folder changes, not another one', async () => {
    vi.useFakeTimers()
    try {
      await mountWindow()
      const calls = vi.mocked(listIN).mock.calls.length
      sseListeners.get('tree')!({ action: 'in', project: 'other' })
      sseListeners.get('tree')!({ action: 'create', path: 'p/x.md' })
      await vi.advanceTimersByTimeAsync(300)
      expect(vi.mocked(listIN).mock.calls.length).toBe(calls)
      sseListeners.get('tree')!({ action: 'in', project: 'p' })
      await vi.advanceTimersByTimeAsync(300)
      expect(vi.mocked(listIN).mock.calls.length).toBe(calls + 1)
    } finally {
      vi.useRealTimers()
    }
  })

  // The list went back to its first page at every event (an upload, a run)
  // and after an action: a folder scrolled past More lost its place.
  it('keeps the pages More added when it reloads, after an event or an action', async () => {
    const many = (n: number, from = 0) =>
      Array.from({ length: n }, (_, i) => file(`p/IN/f${String(from + i).padStart(4, '0')}.pdf`))
    vi.mocked(listIN).mockReset().mockResolvedValueOnce(listing({ files: many(500), next: 'c500' }))
    const w = await mountWindow()
    vi.mocked(listIN).mockResolvedValueOnce(listing({ files: many(3, 500), next: '' }))
    await w.find('[data-in-more]').trigger('click')
    await flushPromises()
    expect(w.findAll('[data-in-file]')).toHaveLength(503)

    vi.useFakeTimers()
    try {
      const calls = vi.mocked(listIN).mock.calls.length
      vi.mocked(listIN).mockResolvedValueOnce(listing({ files: many(503), next: '' }))
      sseListeners.get('tree')!({ action: 'in', project: 'p' })
      await vi.advanceTimersByTimeAsync(300)
      expect(vi.mocked(listIN).mock.calls.slice(calls)).toEqual([['p', expect.objectContaining({ cursor: '', limit: 503 })]])
      expect(w.findAll('[data-in-file]')).toHaveLength(503)
      expect(w.find('[data-in-more]').exists()).toBe(false)
    } finally {
      vi.useRealTimers()
    }

    // A page shorter than asked (the server's largest is 5,000): the rest
    // from its cursor, until the list has what it showed.
    const calls = vi.mocked(listIN).mock.calls.length
    vi.mocked(listIN)
      .mockResolvedValueOnce(listing({ files: many(500), next: 'c500' }))
      .mockResolvedValueOnce(listing({ files: many(3, 500), next: '' }))
    await w.find('[data-in-file="p/IN/f0000.pdf"] [data-in-select]').setValue(true)
    await w.find('[data-in-action="delete"]').trigger('click')
    await flushPromises()
    expect(vi.mocked(listIN).mock.calls.slice(calls)).toEqual([
      ['p', expect.objectContaining({ cursor: '', limit: 503 })],
      ['p', expect.objectContaining({ cursor: 'c500', limit: undefined })],
    ])
    expect(w.findAll('[data-in-file]')).toHaveLength(503)
  })

  // More and a reload at once: the reload dropped More's page and the click,
  // and a More during a reload added the page after the old cursor.
  it('asks the page of a More on its way in the reload, and no More during a load', async () => {
    const many = (n: number, from = 0) =>
      Array.from({ length: n }, (_, i) => file(`p/IN/g${String(from + i).padStart(4, '0')}.pdf`))
    vi.mocked(listIN).mockReset().mockResolvedValueOnce(listing({ files: many(500), next: 'c500' }))
    const w = await mountWindow()
    vi.useFakeTimers()
    try {
      // A More on its way when the folder changes.
      let releaseMore: (l: INListing) => void = () => {}
      vi.mocked(listIN).mockReturnValueOnce(new Promise((r) => (releaseMore = r)))
      await w.find('[data-in-more]').trigger('click')
      const calls = vi.mocked(listIN).mock.calls.length
      let releaseLoad: (l: INListing) => void = () => {}
      vi.mocked(listIN).mockReturnValueOnce(new Promise((r) => (releaseLoad = r)))
      sseListeners.get('tree')!({ action: 'in', project: 'p' })
      await vi.advanceTimersByTimeAsync(300)
      expect(vi.mocked(listIN).mock.calls.slice(calls)).toEqual([['p', expect.objectContaining({ cursor: '', limit: 1000 })]])
      releaseMore(listing({ files: many(500, 500), next: 'c1000' }))
      await flushPromises()

      // During the load, More waits for it.
      expect(w.find('[data-in-more]').attributes('disabled')).toBeDefined()
      await w.find('[data-in-more]').trigger('click')
      expect(vi.mocked(listIN).mock.calls.length).toBe(calls + 1)

      releaseLoad(listing({ files: many(1000), next: 'c1000' }))
      await flushPromises()
      expect(w.findAll('[data-in-file]')).toHaveLength(1000)
      expect(w.find('[data-in-more]').attributes('disabled')).toBeUndefined()
    } finally {
      vi.useRealTimers()
    }
  })

  it('reloads while its IN folder changes without a pause (BUG-146)', async () => {
    vi.useFakeTimers()
    try {
      await mountWindow()
      const calls = vi.mocked(listIN).mock.calls.length
      // An event every 100 ms for 5 s, as with a long upload.
      for (let at = 0; at < 5000; at += 100) {
        sseListeners.get('tree')!({ action: 'in', project: 'p' })
        await vi.advanceTimersByTimeAsync(100)
      }
      expect(vi.mocked(listIN).mock.calls.length).toBeGreaterThanOrEqual(calls + 2)
    } finally {
      vi.useRealTimers()
    }
  })

  describe('a source bound as a folder (IMP-172 phase 2)', () => {
    const source = (over: Partial<INSource> = {}): INSource => ({
      folder: 'nc', plugin: 'storage', source: 'docs', kind: 'webdav', changes: true, move: true, write: false,
      status: 'ok', checked: '2026-10-12T10:00:00Z', every: 60, ...over,
    })
    const remote = (path: string) => file(path, { dir: path.split('/').slice(2, -1).join('/'), source: 'storage/docs', etag: 'e1' })

    it('lists the sources at the root, with their state, and checks one on request', async () => {
      vi.mocked(listIN).mockResolvedValue(listing({
        folders: [{ path: 'fatture', files: 2, bytes: 2048, new: 1 }, { path: 'nc', files: 1, bytes: 10, new: 1 }],
        sources: [source(), source({ folder: 'drive', source: 'drive', status: 'error', error: 'the archive is down' })],
      }))
      const w = await mountWindow()
      expect(w.find('[data-in-source="nc"] [data-in-source-status]').text()).toBe('up to date')
      expect(w.find('[data-in-source="drive"] [data-in-source-error]').text()).toBe('the archive is down')
      // Its folder row: a cloud, no zip, no delete.
      expect(w.find('[data-in-folder="nc"] [data-in-cloud]').exists()).toBe(true)
      expect(w.find('[data-in-delete-folder="nc"]').exists()).toBe(false)
      expect(w.find('[data-in-delete-folder="fatture"]').exists()).toBe(true)
      await w.find('[data-in-refresh="nc"]').trigger('click')
      await flushPromises()
      expect(scanIN).toHaveBeenCalledWith('p', 'nc')
      expect(w.find('[data-in-message]').text()).toContain('Check started')
    })

    it('inside a read-only source: no delete, no move', async () => {
      vi.mocked(listIN).mockResolvedValue(listing({ folders: [{ path: 'nc', files: 1, bytes: 10, new: 1 }], sources: [source()], files: [] }))
      const w = await mountWindow()
      vi.mocked(listIN).mockResolvedValue(listing({ dir: 'nc', folders: [], sources: [source()], files: [remote('p/IN/nc/a.pdf')] }))
      await w.find('[data-in-folder="nc"] [data-in-open]').trigger('click')
      await flushPromises()
      expect(w.find('[data-in-sources]').exists()).toBe(false)
      expect(w.find('[data-in-source-banner]').text()).toContain('Read-only')
      await w.find('[data-in-file="p/IN/nc/a.pdf"] [data-in-select]').setValue(true)
      expect(w.find('[data-in-action="delete"]').exists()).toBe(false)
      expect(w.find('[data-in-no-delete]').text()).toContain('not deleted from here')
      await w.find('[data-in-move-target]').setValue('done')
      expect(w.find('[data-in-action="move"]').attributes('disabled')).toBeDefined()
      expect(w.find('[data-in-action="move"]').attributes('title')).toContain('read-only')
    })

    it('inside a source that moves: the files move inside it', async () => {
      const src = source({ write: true })
      vi.mocked(listIN).mockResolvedValue(listing({ folders: [{ path: 'nc', files: 1, bytes: 10, new: 1 }], sources: [src], files: [] }))
      const w = await mountWindow()
      vi.mocked(listIN).mockResolvedValue(listing({ dir: 'nc', folders: [], sources: [src], files: [remote('p/IN/nc/a.pdf')] }))
      await w.find('[data-in-source-open="nc"]').trigger('click')
      await flushPromises()
      expect(w.find('[data-in-source-banner]').text()).toContain('storage/docs')
      expect(w.find('[data-in-source-banner]').text()).toContain('move inside the source')
      await w.find('[data-in-file="p/IN/nc/a.pdf"] [data-in-select]').setValue(true)
      await w.find('[data-in-move-target]').setValue('done')
      await w.find('[data-in-action="move"]').trigger('click')
      await flushPromises()
      expect(moveIN).toHaveBeenCalledWith('p', 'p/IN/nc/a.pdf', 'done/')
    })
  })
})
