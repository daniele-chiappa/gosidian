import { describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import type { PipelineCatalog } from '@/api/pipelines'

vi.mock('@/api/pipelines', () => ({ getPipelineNodes: vi.fn() }))
import { getPipelineNodes } from '@/api/pipelines'
import { usePipelineCatalog } from '@/composables/pipelineCatalog'

const catalogOf = (type: string) => ({ nodes: [{ type }] }) as unknown as PipelineCatalog

describe('usePipelineCatalog', () => {
  it('keeps the catalog of the last ask when the one before lands after it', async () => {
    let releaseOld: (c: PipelineCatalog) => void = () => {}
    vi.mocked(getPipelineNodes)
      .mockReturnValueOnce(new Promise((r) => (releaseOld = r)))
      .mockResolvedValueOnce(catalogOf('new.node'))
    const { catalog, load, reload } = usePipelineCatalog()
    void load()
    // A plugin was accepted meanwhile: asked again.
    await reload()
    expect(catalog.value).toEqual(catalogOf('new.node'))
    releaseOld(catalogOf('old.node'))
    await flushPromises()
    expect(catalog.value).toEqual(catalogOf('new.node'))
  })
})
