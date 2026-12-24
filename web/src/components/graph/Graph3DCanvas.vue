<script setup lang="ts">
/**
 * Graph3DCanvas — 3d-force-graph (three.js WebGL + d3-force-3d).
 * Optional 3D twin of GraphCanvas: same props/emits contract, same
 * shared adapter/theme modules, orbit camera instead of pan/zoom.
 * The third dimension is free (it emerges from the simulation), not
 * semantic. three.js is heavy, so the whole runtime loads as a lazy
 * chunk only when the user switches a graph window to 3D.
 *
 * Labels: no persistent 3D text sprites (they'd need an extra
 * dependency and clutter fast) — the node tooltip carries the title
 * and hover lights up the 1-hop neighbourhood like the 2D canvas.
 */
import { watch, type Ref } from 'vue'
import type { ForceGraph3DInstance } from '3d-force-graph'
import type { GraphEdge, GraphNode } from '@/api/graph'
import { NODE_REL_SIZE, nodeVal, type FGLink, type FGNode, type ZMode } from './adapter'
import { withAlpha } from './theme'
import { spaceNodes, useForceCanvas } from './useForceCanvas'

interface Props {
  nodes: GraphNode[]
  edges: GraphEdge[]
  zMode?: ZMode
  /** The picture's name, its counts (IMP-224, F-32). */
  label?: string
}
const props = defineProps<Props>()
const emit = defineEmits<{
  (e: 'select', path: string): void
}>()

type Graph3D = ForceGraph3DInstance<FGNode, FGLink>

// Accessors are only re-evaluated when a prop setter fires; re-set
// nodeColor with itself to refresh hover/theme styling.
const redraw = (g: Graph3D) => g.nodeColor(g.nodeColor())

const { host, look, onHover, onEngineStop, linkTouchesHover, graph } = useForceCanvas<Graph3D>({
  data: () => ({ nodes: props.nodes, edges: props.edges }),
  create,
  themed: (g) => redraw(g.backgroundColor(look.theme.bg)),
  given: () => {
    if (props.zMode && props.zMode !== 'free') applyZMode()
  },
  fit: (g) => g.zoomToFit(400, 60),
})

// The tooltip accessor is rendered as HTML by the library; note
// titles are user content, so escape them.
function escapeHTML(s: string): string {
  return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
}

/**
 * Semantic z-axis: pin (fz) or free the third coordinate per mode.
 *  - groups: one plane per color group (spread symmetrically around 0) —
 *    projects/folders become readable layers;
 *  - recency: newer notes float up, older sink (mtime normalized to a
 *    fixed band; unknown mtime sits mid-band);
 *  - free: the simulation owns z (default).
 */
const Z_BAND = 160
function applyZMode() {
  const g = graph()
  if (!g) return
  const { nodes } = g.graphData()
  if (props.zMode === 'groups') {
    const groups = [...new Set(nodes.map((n) => n.group))].sort()
    const gap = groups.length > 1 ? (Z_BAND * 2) / (groups.length - 1) : 0
    const layer = new Map(groups.map((g, i) => [g, -Z_BAND + i * gap]))
    for (const n of nodes) n.fz = layer.get(n.group) ?? 0
  } else if (props.zMode === 'recency') {
    const known = nodes.filter((n) => n.mtime > 0).map((n) => n.mtime)
    const min = Math.min(...known)
    const max = Math.max(...known)
    const span = max - min
    for (const n of nodes) {
      n.fz = n.mtime > 0 && span > 0 ? -Z_BAND + ((n.mtime - min) / span) * Z_BAND * 2 : 0
    }
  } else {
    for (const n of nodes) n.fz = undefined
  }
  g.d3ReheatSimulation()
}

watch(
  () => props.zMode,
  () => applyZMode(),
)

async function create(host: Ref<HTMLElement | null>): Promise<Graph3D | null> {
  const [{ default: ForceGraph3D }, { forceCollide }] = await Promise.all([
    import('3d-force-graph'),
    import('d3-force-3d'),
  ])
  if (!host.value) return null // unmounted while the chunk loaded

  const box = host.value.getBoundingClientRect()
  // The shipped d.ts binds the exported const to the *default* node/link
  // generics (they sit on the interface, not on the `new` signature), so
  // retype the constructor to get FGNode/FGLink-aware accessors.
  const Ctor = ForceGraph3D as unknown as new (element: HTMLElement) => Graph3D
  const g = new Ctor(host.value)
    .width(box.width)
    .height(box.height)
    .backgroundColor(look.theme.bg)
    .showNavInfo(false)
    .nodeRelSize(NODE_REL_SIZE)
    .nodeVal(nodeVal)
    .nodeLabel((n) => escapeHTML(n.label))
    .nodeColor((n) => {
      if (look.hover && look.hover.id === n.id) return look.theme.warning
      const base = look.groupColor(n.group)
      return look.hover && !look.lit.has(n.id) ? withAlpha(look.theme.textMuted, 0.15) : base
    })
    .linkColor((l) => {
      if (linkTouchesHover(l)) return look.theme.accent
      const base = l.cross ? 0.35 : 0.7
      return withAlpha(look.theme.textMuted, look.hover ? base * 0.25 : base)
    })
    // Width 0 renders cheap 1px lines; highlighted links get a thin
    // cylinder so the hovered neighbourhood pops.
    .linkWidth((l) => (linkTouchesHover(l) ? 1.2 : 0))
    .linkOpacity(0.45)
    .warmupTicks(60)
    .cooldownTime(6000)
    .d3AlphaMin(0.015)
    // The interaction callbacks are typed against the base NodeObject
    // (the generics don't flow through them in the shipped d.ts), so
    // narrow back to FGNode here.
    .onNodeClick((node) => emit('select', (node as FGNode).id))
    .onNodeHover((n) => {
      onHover((n as FGNode | null) ?? null)
      redraw(g)
    })
    .onEngineStop(onEngineStop)

  spaceNodes(g, forceCollide)
  return g
}
</script>

<template>
  <div
    ref="host"
    class="w-full h-full bg-bg overflow-hidden"
    role="img"
    :aria-label="label"
  />
</template>
