<script setup lang="ts">
/**
 * GraphCanvas — force-graph (canvas 2D + live d3-force simulation).
 * Replaces the former Cytoscape+fcose static layout: nodes are now
 * draggable, collision-separated, colored per group and labelled with
 * zoom-level LOD, which is what keeps a dense vault readable. The
 * runtime is dynamically imported so routes that never open a graph
 * window don't pay for it.
 *
 * The component is presentational: it receives `nodes` + `edges` and
 * emits `select(path)` when the user clicks a node. Filter state
 * lives in the parent (GraphView, whose URL stays sharable, or a note's
 * GraphBlock).
 *
 * Layout stability: on every data change the current node positions
 * are fed back as seeds (see adapter.toForceGraph), so tweaking a
 * filter refines the picture instead of re-rolling it.
 *
 * Theme: canvas colors can't reference CSS `var(--color-x)`, so the
 * tokens are resolved up front via getComputedStyle and re-resolved
 * when the `data-preset` attribute on <html> changes (Mocha → Latte
 * etc. without remounting). Group colors are HSL-generated from the
 * group name, with lightness picked for the current bg luminance.
 */
import { onBeforeUnmount, type Ref } from 'vue'
import type ForceGraph from 'force-graph'
import type { GraphEdge, GraphNode } from '@/api/graph'
import { NODE_REL_SIZE, nodeRadius, nodeVal, type FGLink, type FGNode } from './adapter'
import { withAlpha } from './theme'
import { spaceNodes, useForceCanvas } from './useForceCanvas'

interface Props {
  nodes: GraphNode[]
  edges: GraphEdge[]
  /** The picture's name, its counts (IMP-224, F-32). */
  label?: string
}
const props = defineProps<Props>()
const emit = defineEmits<{
  (e: 'select', path: string): void
}>()

type Graph2D = ForceGraph<FGNode, FGLink>

// Labels fade in between these zoom levels; below the range the
// canvas shows shape only (hover always reveals the full title).
// High-degree nodes get an earlier fade-in (up to HUB_LABEL_BOOST
// sooner): at mid zoom the hubs are readable first, the long tail
// arrives as you zoom in.
const LABEL_FADE_START = 1.0
const LABEL_FADE_RANGE = 0.5
const LABEL_MAX_CHARS = 28
const HUB_LABEL_BOOST = 0.6

// Below this zoom, weight-1 links outside the hovered neighbourhood are
// hidden: the unreadable background lattice disappears with distance.
const WEAK_LINK_MIN_ZOOM = 0.5
let currentZoom = 1

// force-graph redraws on pointer interaction, and each frame reads `look`:
// what is under the pointer, and the theme's colours.
let fitTimer = 0
const { host, look, onHover, onEngineStop, linkTouchesHover, graph } = useForceCanvas<Graph2D>({
  data: () => ({ nodes: props.nodes, edges: props.edges }),
  create,
  // Any prop setter triggers a redraw; the accessors re-read the theme.
  themed: (g) => g.nodeRelSize(NODE_REL_SIZE),
  resized: (g) => g.zoomToFit(200, 40),
  fit: (g) => {
    g.zoomToFit(300, 40)
    // zoomToFit on a tiny ego graph can over-zoom past readability;
    // clamp after the transition settles.
    window.clearTimeout(fitTimer)
    fitTimer = window.setTimeout(() => {
      const now = graph()
      if (now && now.zoom() > 3) now.zoom(3, 200)
    }, 350)
  },
})
onBeforeUnmount(() => window.clearTimeout(fitTimer))

function trimLabel(label: string): string {
  return label.length > LABEL_MAX_CHARS ? label.slice(0, LABEL_MAX_CHARS - 1) + '…' : label
}

function drawNode(node: FGNode, ctx: CanvasRenderingContext2D, scale: number) {
  const r = nodeRadius(node)
  const { theme } = look
  const hovered = look.hover !== null && look.hover.id === node.id
  const lit = look.lit.has(node.id)
  const dimmed = look.hover !== null && !lit
  const x = node.x ?? 0
  const y = node.y ?? 0

  ctx.globalAlpha = dimmed ? 0.15 : 1
  ctx.beginPath()
  ctx.arc(x, y, r, 0, 2 * Math.PI)
  ctx.fillStyle = hovered ? theme.warning : look.groupColor(node.group)
  ctx.fill()
  if (hovered || lit) {
    ctx.lineWidth = Math.max(1.5 / scale, 0.75)
    ctx.strokeStyle = hovered ? theme.warning : theme.accent
    ctx.stroke()
  }

  // Label LOD: fade in with zoom; hover shows the neighbourhood's
  // full titles regardless of zoom level.
  const fadeStart = LABEL_FADE_START - (Math.min(node.degree, 24) / 24) * HUB_LABEL_BOOST
  const zoomAlpha = Math.min(Math.max((scale - fadeStart) / LABEL_FADE_RANGE, 0), 1)
  const labelAlpha = hovered || (lit && look.hover !== null) ? 1 : zoomAlpha
  if (labelAlpha > 0 && !dimmed) {
    const fontSize = (hovered ? 13 : 11) / scale
    ctx.font = `${hovered ? 600 : 400} ${fontSize}px ui-sans-serif, system-ui, sans-serif`
    ctx.textAlign = 'center'
    ctx.textBaseline = 'top'
    const label = hovered ? node.label : trimLabel(node.label)
    const ty = y + r + 2 / scale
    ctx.globalAlpha = labelAlpha
    ctx.lineWidth = 3 / scale
    ctx.strokeStyle = theme.bg
    ctx.strokeText(label, x, ty)
    ctx.fillStyle = theme.text
    ctx.fillText(label, x, ty)
  }
  ctx.globalAlpha = 1
}

async function create(host: Ref<HTMLElement | null>): Promise<Graph2D | null> {
  const [{ default: ForceGraphCtor }, { forceCollide, forceX, forceY }] = await Promise.all([
    import('force-graph'),
    import('d3-force-3d'),
  ])
  if (!host.value) return null // unmounted while the chunk loaded

  const box = host.value.getBoundingClientRect()
  const g = new ForceGraphCtor<FGNode, FGLink>(host.value)
    .width(box.width)
    .height(box.height)
    .minZoom(0.2)
    .maxZoom(8)
    .nodeRelSize(NODE_REL_SIZE)
    .nodeVal(nodeVal)
    .nodeLabel(() => '') // we paint labels ourselves; suppress the tooltip
    .nodeCanvasObjectMode(() => 'replace')
    .nodeCanvasObject(drawNode)
    .linkColor((l) => {
      if (linkTouchesHover(l)) return look.theme.accent
      const base = l.cross ? 0.25 : 0.45
      return withAlpha(look.theme.textMuted, look.hover ? base * 0.25 : base)
    })
    .linkWidth((l) => {
      const w = 0.8 + Math.min(l.count, 6) * 0.4
      return linkTouchesHover(l) ? w + 1 : w
    })
    .linkLineDash((l) => (l.cross ? [4, 3] : null))
    .linkVisibility((l) => currentZoom >= WEAK_LINK_MIN_ZOOM || l.count > 1 || linkTouchesHover(l))
    .onZoom(({ k }) => {
      currentZoom = k
    })
    .warmupTicks(60)
    .cooldownTime(6000)
    .d3AlphaMin(0.015)
    .onNodeClick((node) => emit('select', node.id))
    .onNodeHover(onHover)
    .onEngineStop(onEngineStop)

  spaceNodes(g, forceCollide)
  // A weak pull toward the center, so disconnected components don't drift apart.
  g.d3Force('x', forceX<FGNode>(0).strength(0.04))
  g.d3Force('y', forceY<FGNode>(0).strength(0.04))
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
