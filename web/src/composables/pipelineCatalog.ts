import { ref } from 'vue'
import { getPipelineNodes, type PipelineCatalog } from '@/api/pipelines'

// The node types of the pipelines (IMP-169, F4), asked once and shared by
// the drawings and editors of a page; reload() asks again (a plugin
// accepted meanwhile). When the request fails the catalog stays unknown
// (null) and the next load asks again: the drawings work without it, the
// editor offers no types.

const catalog = ref<PipelineCatalog | null>(null)
let pending: Promise<PipelineCatalog | null> | null = null

export function usePipelineCatalog() {
  function load(): Promise<PipelineCatalog | null> {
    if (pending) return pending
    // Only the last ask writes the catalog: after a reload, the answer to
    // the ask before it landed later and put the old catalog back.
    const mine: Promise<PipelineCatalog | null> = getPipelineNodes()
      .then((c) => {
        if (pending === mine) catalog.value = c
        return catalog.value
      })
      .catch(() => {
        if (pending === mine) pending = null
        return catalog.value
      })
    pending = mine
    return mine
  }
  function reload(): Promise<PipelineCatalog | null> {
    pending = null
    return load()
  }
  return { catalog, load, reload }
}
