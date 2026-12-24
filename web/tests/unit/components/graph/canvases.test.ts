import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import type { GraphEdge, GraphNode } from '@/api/graph'
import type { FGLink, FGNode } from '@/components/graph/adapter'

// The two pictures of the graph, on a stand-in of the libraries that draw
// them (a canvas and WebGL, which happy-dom has not): what each keeps for a
// pointer over a node, for new data, a new theme, a new size and its end.

type Data = { nodes: FGNode[]; links: FGLink[] }
interface Fake {
  el: HTMLElement
  set: Record<string, unknown>
  destroyed: boolean
  fits: number
}
const made: Fake[] = []
/** force-graph's chain: a call with a value sets it, without one gives it. */
function fakeGraph(el: HTMLElement) {
  const fake: Fake = { el, set: { graphData: { nodes: [], links: [] } }, destroyed: false, fits: 0 }
  made.push(fake)
  const own: Record<string, (...a: unknown[]) => unknown> = {
    d3Force: () => undefined,
    d3ReheatSimulation: () => {},
    zoomToFit: () => fake.fits++,
    zoom: () => 1,
    _destructor: () => (fake.destroyed = true),
  }
  const chain: object = new Proxy({}, {
    get: (_, key: string) =>
      // No promise: the graph comes out of an async function as it is.
      key === 'then'
        ? undefined
        : (own[key] ??
          ((...args: unknown[]) => {
            if (!args.length) return fake.set[key]
            fake.set[key] = args[0]
            return chain
          })),
  })
  return chain
}
vi.mock('force-graph', () => ({ default: function (el: HTMLElement) { return fakeGraph(el) } }))
vi.mock('3d-force-graph', () => ({ default: function (el: HTMLElement) { return fakeGraph(el) } }))
vi.mock('d3-force-3d', () => ({
  forceCollide: () => ({}),
  forceX: () => ({ strength: () => ({}) }),
  forceY: () => ({ strength: () => ({}) }),
}))

import GraphCanvas from '@/components/graph/GraphCanvas.vue'
import Graph3DCanvas from '@/components/graph/Graph3DCanvas.vue'

const node = (id: string): GraphNode => ({ id, label: id.toUpperCase(), degree: 1, project: 'p' }) as GraphNode
const edge = (source: string, target: string): GraphEdge => ({ source, target, count: 1 }) as GraphEdge
const NODES = [node('p/a.md'), node('p/b.md'), node('p/c.md')]
const EDGES = [edge('p/a.md', 'p/b.md')]

const resizers: (() => void)[] = []
class FakeResize {
  constructor(fn: () => void) {
    resizers.push(fn)
  }
  observe() {}
  disconnect() {
    resizers.length = 0
  }
}

describe.each([
  { kind: '2D', view: GraphCanvas },
  { kind: '3D', view: Graph3DCanvas },
])('the graph in $kind', ({ kind, view }) => {
  let w: ReturnType<typeof open>
  const open = () => mount(view as typeof GraphCanvas, { props: { nodes: NODES, edges: EDGES, label: '3 notes' }, attachTo: document.body })
  const graph = () => made.at(-1)!
  const data = () => graph().set.graphData as Data
  const accessor = <A, R>(name: string) => graph().set[name] as (a: A) => R
  const link = () => data().links[0]!
  const nodeOf = (id: string) => data().nodes.find((n) => n.id === id)!

  beforeEach(async () => {
    made.length = 0
    resizers.length = 0
    vi.stubGlobal('ResizeObserver', FakeResize)
    vi.stubGlobal('requestAnimationFrame', (fn: () => void) => (fn(), 1))
    vi.stubGlobal('cancelAnimationFrame', () => {})
    document.documentElement.style.setProperty('--color-accent', '1 2 3')
    w = open()
    await flushPromises()
    await vi.dynamicImportSettled()
    await flushPromises()
  })
  afterEach(() => {
    w.unmount()
    vi.unstubAllGlobals()
    document.documentElement.removeAttribute('data-preset')
  })

  it('draws the nodes and the links in its host, named by its counts', () => {
    expect(made).toHaveLength(1)
    expect(w.attributes()).toMatchObject({ role: 'img', 'aria-label': '3 notes' })
    expect(graph().el).toBe(w.element)
    expect(data().nodes.map((n) => n.id)).toEqual(['p/a.md', 'p/b.md', 'p/c.md'])
    expect(data().links).toHaveLength(1)
  })

  it('lights the links of the node under the pointer, and dims the others', () => {
    const width = accessor<FGLink, number>('linkWidth')
    const color = accessor<FGLink, string>('linkColor')
    const plain = [width(link()), color(link())]
    const hover = accessor<FGNode | null, void>('onNodeHover')
    hover(nodeOf('p/a.md'))
    expect(width(link())).toBeGreaterThan(plain[0] as number)
    expect(color(link())).not.toBe(plain[1])
    hover(nodeOf('p/c.md'))
    expect(width(link())).toBe(plain[0])
    expect(color(link())).not.toBe(plain[1])
    hover(null)
    expect([width(link()), color(link())]).toEqual(plain)
  })

  it('opens the node clicked', () => {
    accessor<FGNode, void>('onNodeClick')(nodeOf('p/b.md'))
    expect(w.emitted('select')).toEqual([['p/b.md']])
  })

  it('keeps the places of the nodes at new data, forgets the pointer and fits it once settled', async () => {
    Object.assign(nodeOf('p/a.md'), { x: 7, y: 9, z: 11 })
    accessor<FGNode | null, void>('onNodeHover')(nodeOf('p/a.md'))
    const lit = accessor<FGLink, number>('linkWidth')(link())
    await w.setProps({ nodes: [node('p/a.md'), node('p/b.md'), node('p/d.md')] })
    expect(nodeOf('p/a.md')).toMatchObject(kind === '3D' ? { x: 7, y: 9, z: 11 } : { x: 7, y: 9 })
    expect(nodeOf('p/d.md').x).toBeUndefined()
    expect(accessor<FGLink, number>('linkWidth')(link())).toBeLessThan(lit)
    const stop = graph().set.onEngineStop as () => void
    const fits = graph().fits
    stop()
    stop()
    expect(graph().fits).toBe(fits + 1)
  })

  it('reads the colours again when the theme changes, without a new graph', async () => {
    accessor<FGNode | null, void>('onNodeHover')(nodeOf('p/a.md'))
    const color = accessor<FGLink, string>('linkColor')
    const before = color(link())
    document.documentElement.style.setProperty('--color-accent', '200 100 50')
    document.documentElement.setAttribute('data-preset', 'tokyo-night')
    await vi.waitFor(() => expect(color(link())).not.toBe(before))
    expect(made).toHaveLength(1)
  })

  it('follows the size of its host, and goes with it', async () => {
    vi.spyOn(w.element, 'getBoundingClientRect').mockReturnValue({ width: 320, height: 200 } as DOMRect)
    const fits = graph().fits
    resizers.forEach((fn) => fn())
    expect([graph().set.width, graph().set.height]).toEqual([320, 200])
    // The flat picture is fitted again; the camera of the other stays.
    expect(graph().fits).toBe(kind === '2D' ? fits + 1 : fits)
    const g = graph()
    w.unmount()
    expect(g.destroyed).toBe(true)
    expect(resizers).toHaveLength(0)
  })

  it('draws nothing when it closes while the library loads', async () => {
    const n = made.length
    const other = open()
    other.unmount()
    await flushPromises()
    await vi.dynamicImportSettled()
    expect(made.length).toBe(n)
  })
})
