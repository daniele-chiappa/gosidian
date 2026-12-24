/**
 * What the two pictures of the graph, the 2D canvas and the 3D one, do the
 * same way around their library: the pointer's neighbourhood, the colours
 * of the theme, new data over the places the nodes had, the size of the
 * host, and the end. Each picture makes its own graph and says how it is
 * drawn again.
 */
import { onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import type { GraphEdge, GraphNode } from '@/api/graph'
import { buildAdjacency, endpointId, nodeRadius, toForceGraph, type FGData, type FGLink, type FGNode } from './adapter'
import { makeGroupColor, resolveTheme } from './theme'

/** What both libraries' graphs have that the pictures share. */
interface ForceCanvas {
  graphData(): object
  graphData(data: FGData): unknown
  width(px: number): unknown
  height(px: number): unknown
  _destructor(): void
}

export interface ForceCanvasOptions<G extends ForceCanvas> {
  data: () => { nodes: GraphNode[]; edges: GraphEdge[] }
  /** Loads the library and makes the graph in the host, null when the host went meanwhile. */
  create: (host: Ref<HTMLElement | null>) => Promise<G | null>
  /** The colours changed: the picture is drawn again. */
  themed: (graph: G) => void
  /** Data just given to the graph. */
  given?: (graph: G) => void
  /** The host has another size, which the graph took. */
  resized?: (graph: G) => void
  /** The simulation settled, the first time since the data. */
  fit: (graph: G) => void
}

type Force = { strength?: (n: number) => unknown; distanceMax?: (n: number) => unknown; distance?: (n: number) => unknown }

/**
 * The spacing both pictures share, the "less hairball" knobs: a stronger
 * short-range repulsion, and collision at label-friendly radii.
 */
export function spaceNodes(
  graph: { d3Force(name: string): unknown; d3Force(name: string, force: never): unknown },
  forceCollide: typeof import('d3-force-3d').forceCollide,
) {
  const charge = graph.d3Force('charge') as Force | undefined
  charge?.strength?.(-70)
  charge?.distanceMax?.(400)
  ;(graph.d3Force('link') as Force | undefined)?.distance?.(40)
  graph.d3Force('collide', forceCollide<FGNode>((n) => nodeRadius(n) + 5) as never)
}

/** What the paint accessors read, frame by frame. */
export interface CanvasLook {
  theme: ReturnType<typeof resolveTheme>
  groupColor: ReturnType<typeof makeGroupColor>
  /** The node under the pointer, and it with its neighbours. */
  hover: FGNode | null
  lit: Set<string>
}

export function useForceCanvas<G extends ForceCanvas>(o: ForceCanvasOptions<G>) {
  const host = ref<HTMLDivElement | null>(null)
  let graph: G | null = null
  let presetObserver: MutationObserver | null = null
  let resizeObserver: ResizeObserver | null = null
  let resizeRaf = 0
  let pendingFit = false
  let adjacency = new Map<string, Set<string>>()

  const look: CanvasLook = { ...colors(), hover: null, lit: new Set() }
  function colors() {
    const theme = resolveTheme()
    return { theme, groupColor: makeGroupColor(theme) }
  }

  function onHover(node: FGNode | null) {
    look.hover = node
    look.lit = new Set(node ? [node.id, ...(adjacency.get(node.id) ?? [])] : [])
  }

  function linkTouchesHover(l: FGLink): boolean {
    const id = look.hover?.id
    return id !== undefined && (endpointId(l.source) === id || endpointId(l.target) === id)
  }

  function onEngineStop() {
    if (!pendingFit || !graph) return
    pendingFit = false
    o.fit(graph)
  }

  function apply() {
    if (!graph) return
    const prev = new Map<string, { x: number; y: number; z?: number }>()
    for (const n of (graph.graphData() as FGData).nodes) {
      if (n.x !== undefined && n.y !== undefined) prev.set(n.id, { x: n.x, y: n.y, z: n.z })
    }
    const { nodes, edges } = o.data()
    const data = toForceGraph(nodes, edges, prev)
    adjacency = buildAdjacency(data)
    onHover(null)
    pendingFit = true
    graph.graphData(data)
    o.given?.(graph)
  }

  onMounted(async () => {
    const made = await o.create(host)
    if (!host.value) made?._destructor() // closed as the graph was made
    if (!made || !host.value) return
    graph = made
    apply()

    // React to preset switches (Mocha → Latte → Tokyo Night, etc.) so
    // the canvas reflects the new tokens without a remount.
    presetObserver = new MutationObserver(() => {
      Object.assign(look, colors())
      if (graph) o.themed(graph)
    })
    presetObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-preset'],
    })

    // Track the host box — e.g. a plancia window cycling its width step,
    // or the sidebar drag. force-graph sizes to the window by default,
    // so the explicit width/height must follow the container; rAF-
    // coalesced so a drag doesn't thrash.
    resizeObserver = new ResizeObserver(() => {
      if (resizeRaf) cancelAnimationFrame(resizeRaf)
      resizeRaf = requestAnimationFrame(() => {
        if (!graph || !host.value) return
        const box = host.value.getBoundingClientRect()
        graph.width(box.width)
        graph.height(box.height)
        o.resized?.(graph)
      })
    })
    resizeObserver.observe(host.value)
  })

  onBeforeUnmount(() => {
    presetObserver?.disconnect()
    resizeObserver?.disconnect()
    if (resizeRaf) cancelAnimationFrame(resizeRaf)
    graph?._destructor()
    graph = null
  })

  watch(() => Object.values(o.data()), apply)

  return { host, look, onHover, onEngineStop, linkTouchesHover, graph: () => graph }
}
