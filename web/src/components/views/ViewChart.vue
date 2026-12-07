<script setup lang="ts">
/**
 * ViewChart — a ```view with `as: chart` (IMP-171): the lines, bars or
 * points the server computed, drawn in SVG with the theme's colours.
 * Pointer and arrow keys read the values at an x (a point's note on a
 * point chart); a click, or Enter, opens the note behind a value when it
 * is one. Under the chart, its table, for whoever does not read the
 * drawing. Loaded with the first note that has a chart.
 */
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ChartSeries, ViewColumn, ViewData } from '@/api/preview'
import { useExtraCatalog } from '@/composables/useExtraCatalog'
import { useFieldNames } from './fieldNames'
import { axisValue, barPath, linear, medianStep, nearest, niceTicks, runs, timeTicks } from './chartScale'

const props = defineProps<{ view: ViewData }>()
// A note's address, as planciaKey's noteHref writes it: imported, the
// chart's chunk reached plancia and the locales, and the first load split
// in one more chunk.
const noteHref = (p: string): string => '/notes/' + p.split('/').map(encodeURIComponent).join('/')
const { t, locale } = useI18n()
const { fieldName, valueName } = useFieldNames()
const { ready } = useExtraCatalog('chart')

const ch = computed(() => props.view.chart!)
const H = 240
const TOP = 12
const BOTTOM = 26

// The width the note gives the chart.
const root = ref<HTMLElement | null>(null)
const width = ref(640)
let observer: ResizeObserver | null = null
onMounted(() => {
  if (!root.value) return
  width.value = root.value.clientWidth || width.value
  if (typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(([e]) => {
      if (e && e.contentRect.width > 0) width.value = Math.round(e.contentRect.width)
    })
    observer.observe(root.value)
  }
})
onBeforeUnmount(() => observer?.disconnect())

// --- Names and numbers ----------------------------------------------------

const number = computed(() => new Intl.NumberFormat(String(locale.value), { maximumFractionDigits: 2 }))
const fmt = (v: number | null | undefined) => (v == null ? '—' : number.value.format(v))

const yColumn = (name: string): ViewColumn => ch.value.y?.find((c) => c.name === name) ?? { name }

function seriesLabel(s: ChartSeries): string {
  if (s.other) return t('chart.other')
  if (props.view.group) return s.name === '' ? t('chart.no_value') : valueName(props.view.group, s.name)
  if (s.name === '') return t('chart.notes')
  return fieldName(yColumn(s.name))
}

function xText(v: string, long = false): string {
  if (v === '') return t('chart.no_value')
  const c = ch.value
  if (c.x_type === 'date') {
    const ms = axisValue('date', v)
    if (ms === null) return v
    const timed = v.length > 10
    return new Intl.DateTimeFormat(String(locale.value), long
      ? { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric', ...(timed ? { hour: '2-digit', minute: '2-digit' } : {}) }
      : { day: 'numeric', month: 'short' }).format(ms)
  }
  if (c.x_type === 'number') return fmt(Number(v))
  return valueName(c.x, v)
}

/** What the chart draws: "Sleep, Deep sleep by Date", "total of Steps by Week". */
const caption = computed(() => {
  const c = ch.value
  let what = c.y?.length ? c.y.map((col) => fieldName(col)).join(', ') : t('chart.notes')
  if (c.kind !== 'point' && c.y?.length && c.aggregate && c.aggregate !== 'avg') {
    what = t(`chart.aggregate.${c.aggregate}`, { what })
  }
  const text = t('chart.caption', { what, x: fieldName(c.x) })
  return text.charAt(0).toUpperCase() + text.slice(1)
})

// --- Series and colours ---------------------------------------------------

/** The colour slot of a series: an option keeps its colour whatever a filter leaves out; null is the muted Other. */
function slot(s: ChartSeries, i: number): number | null {
  if (s.other || (ch.value.kind === 'point' && i >= 3)) return null
  const opts = props.view.group?.options
  if (opts?.length) {
    const k = opts.indexOf(s.name)
    if (k >= 0 && k < 8) return k
  }
  return i % 8
}
const colorOf = (k: number | null) => (k === null ? 'rgb(var(--color-text-muted))' : `var(--chart-${k + 1})`)

const series = computed(() => ch.value.series.map((s, i) => ({ s, i, color: colorOf(slot(s, i)), label: seriesLabel(s) })))

/** The legend: a series each, two or more of them; the points past three as one Other. */
const legend = computed(() => {
  if (series.value.length < 2) return []
  const out: { label: string; color: string }[] = []
  for (const e of series.value) {
    const muted = slot(e.s, e.i) === null
    if (muted && out.some((o) => o.label === t('chart.other'))) continue
    out.push({ label: muted ? t('chart.other') : e.label, color: e.color })
  }
  return out
})

// --- The axes -------------------------------------------------------------

const xs = computed(() => ch.value.xs ?? [])
const numericX = computed(() => ch.value.x_type !== 'category')

/** The y domain: bars from zero, stacked when group_by makes the series. */
const stacked = computed(() => ch.value.kind === 'bar' && !!props.view.group && series.value.length > 1)
const yDomain = computed(() => {
  const vals: number[] = []
  const c = ch.value
  if (c.kind === 'point') {
    for (const s of c.series) for (const p of s.points ?? []) vals.push(p.y)
  } else if (stacked.value) {
    xs.value.forEach((_, i) => {
      let pos = 0
      let neg = 0
      for (const s of c.series) {
        const v = s.values?.[i] ?? 0
        if (v >= 0) pos += v
        else neg += v
      }
      vals.push(pos, neg)
    })
  } else {
    for (const s of c.series) {
      for (const v of s.values ?? []) if (v != null) vals.push(v)
      for (const v of [...(s.low ?? []), ...(s.high ?? [])]) if (v != null) vals.push(v)
    }
  }
  if (!vals.length) vals.push(0, 1)
  let min = Math.min(...vals)
  let max = Math.max(...vals)
  if (c.kind === 'bar') {
    min = Math.min(0, min)
    max = Math.max(0, max)
  }
  return niceTicks(min, max, 5)
})
const compact = computed(() => Math.max(Math.abs(yDomain.value.min), Math.abs(yDomain.value.max)) >= 10_000)
const tickFmt = computed(() =>
  compact.value
    ? new Intl.NumberFormat(String(locale.value), { notation: 'compact', maximumFractionDigits: 1 })
    : number.value,
)
const yLabels = computed(() => yDomain.value.ticks.map((v) => tickFmt.value.format(v)))
const left = computed(() => Math.max(28, Math.max(...yLabels.value.map((l) => l.length)) * 6.5 + 12))
const y = computed(() => linear(yDomain.value.min, yDomain.value.max, H - BOTTOM, TOP))

/** The end labels of two to four lines, when they do not collide; else the legend alone. */
const endLabels = computed(() => {
  const c = ch.value
  if (c.kind !== 'line' || series.value.length < 2 || series.value.length > 4 || width.value < 480) return []
  const out = series.value.map((e) => {
    const vals = e.s.values ?? []
    let i = vals.length - 1
    while (i >= 0 && vals[i] == null) i--
    return { label: e.label, color: e.color, i, y: i >= 0 ? y.value(vals[i]!) : NaN }
  })
  if (out.some((o) => o.i < 0)) return []
  const ys = out.map((o) => o.y).sort((a, b) => a - b)
  for (let k = 1; k < ys.length; k++) if (ys[k]! - ys[k - 1]! < 13) return []
  return out
})
const right = computed(() =>
  endLabels.value.length ? Math.min(120, Math.max(...endLabels.value.map((l) => l.label.length)) * 6.5 + 16) : 14,
)

/** The positions of the xs (line and bar), and how wide a slot is. */
const xPos = computed((): { at: number[]; slot: number } => {
  const n = xs.value.length
  // A line keeps its end markers off the edges.
  const inset = ch.value.kind === 'line' ? 6 : 0
  const x0 = left.value + inset
  const x1 = width.value - right.value - inset
  if (!n) return { at: [], slot: 0 }
  if (!numericX.value) {
    const step = (x1 - x0) / n
    return { at: xs.value.map((_, i) => x0 + step * (i + 0.5)), slot: step }
  }
  const vals = xs.value.map((v) => axisValue(ch.value.x_type, v) ?? 0)
  const step = medianStep(vals) || (ch.value.x_type === 'date' ? 86_400_000 : 1)
  const pad = ch.value.kind === 'bar' || n === 1 ? step / 2 : 0
  const scale = linear(Math.min(...vals) - pad, Math.max(...vals) + pad, x0, x1)
  const at = vals.map(scale)
  let minGap = x1 - x0
  for (let i = 1; i < at.length; i++) minGap = Math.min(minGap, at[i]! - at[i - 1]!)
  return { at, slot: n === 1 ? x1 - x0 : minGap }
})

/** The ticks of the x axis. */
const xTicks = computed((): { x: number; label: string }[] => {
  const c = ch.value
  const x0 = left.value
  const x1 = width.value - right.value
  const room = Math.max(1, Math.floor((x1 - x0) / 72))
  if (c.kind === 'point' && numericX.value) {
    if (!pointXs.value.length) return []
    const dom = pointDomain.value
    if (c.x_type === 'date') {
      const { ticks, unit } = timeTicks(dom.min, dom.max, room)
      const df = new Intl.DateTimeFormat(String(locale.value), dateTickFormat(unit))
      return ticks.map((ms) => ({ x: pointScale.value(ms), label: df.format(ms) }))
    }
    return dom.ticks.map((v) => ({ x: pointScale.value(v), label: fmt(v) }))
  }
  if (numericX.value && c.x_type === 'date' && xs.value.length) {
    const vals = xs.value.map((v) => axisValue('date', v) ?? 0)
    const scaleBack = xPos.value.at
    const lo = Math.min(...vals)
    const hi = Math.max(...vals)
    const s = linear(lo, hi === lo ? lo + 1 : hi, scaleBack[0]!, scaleBack[scaleBack.length - 1]!)
    const { ticks, unit } = timeTicks(lo, hi, room)
    const df = new Intl.DateTimeFormat(String(locale.value), dateTickFormat(unit))
    return ticks.map((ms) => ({ x: xs.value.length === 1 ? scaleBack[0]! : s(ms), label: df.format(ms) }))
  }
  if (numericX.value && xs.value.length) {
    const vals = xs.value.map(Number)
    const nt = niceTicks(Math.min(...vals), Math.max(...vals), room)
    const lo = Math.min(...vals)
    const hi = Math.max(...vals)
    const at = xPos.value.at
    const s = linear(lo, hi === lo ? lo + 1 : hi, at[0]!, at[at.length - 1]!)
    return nt.ticks.filter((v) => v >= lo && v <= hi).map((v) => ({ x: s(v), label: fmt(v) }))
  }
  // Categories: as many labels as fit, the others in the tooltip and the table.
  const labels = c.kind === 'point' ? pointCats.value : xs.value
  const at = c.kind === 'point' ? labels.map((_, i) => catPos(i, labels.length)) : xPos.value.at
  const longest = Math.max(1, ...labels.map((l) => Math.min(14, xText(l).length)))
  const every = Math.max(1, Math.ceil(labels.length / Math.max(1, Math.floor((x1 - x0) / (longest * 6.5 + 10)))))
  return labels
    .map((l, i) => ({ x: at[i]!, label: short(xText(l)), i }))
    .filter((e) => e.i % every === 0)
})
const short = (s: string) => (s.length > 14 ? s.slice(0, 13) + '…' : s)
/** A label at an end of the axis stays inside the chart. */
const tickAnchor = (x: number) => (x < left.value + 24 ? 'start' : x > width.value - right.value - 24 ? 'end' : 'middle')
const dateTickFormat = (unit: 'day' | 'month' | 'year'): Intl.DateTimeFormatOptions =>
  unit === 'day' ? { day: 'numeric', month: 'short' } : unit === 'month' ? { month: 'short', year: '2-digit' } : { year: 'numeric' }

// --- Points (chart: point) ------------------------------------------------

const allPoints = computed(() => series.value.flatMap((e) => (e.s.points ?? []).map((p) => ({ ...p, e }))))
const pointCats = computed(() => {
  const out: string[] = []
  for (const p of allPoints.value) if (!out.includes(p.x)) out.push(p.x)
  return out
})
const pointXs = computed(() => allPoints.value.map((p) => axisValue(ch.value.x_type, p.x)).filter((v): v is number => v !== null))
/** The x domain of a point chart: its dates with a little room, or clean numbers. */
const pointDomain = computed((): { min: number; max: number; ticks: number[] } => {
  const v = pointXs.value
  if (!v.length) return { min: 0, max: 1, ticks: [] }
  const lo = Math.min(...v)
  const hi = Math.max(...v)
  if (ch.value.x_type === 'date') {
    const pad = (hi - lo) * 0.03 || 86_400_000
    return { min: lo - pad, max: hi + pad, ticks: [] }
  }
  return niceTicks(lo, hi, 5)
})
const pointScale = computed(() => linear(pointDomain.value.min, pointDomain.value.max, left.value, width.value - right.value))
const pointYLabel = computed(() =>
  (ch.value.y?.length ?? 0) > 1 ? t('chart.value') : fieldName(ch.value.y?.[0] ?? { name: '' }),
)
function catPos(i: number, n: number): number {
  const step = (width.value - right.value - left.value) / Math.max(1, n)
  return left.value + step * (i + 0.5)
}
const dots = computed(() =>
  allPoints.value.map((p) => {
    const v = axisValue(ch.value.x_type, p.x)
    const cx = numericX.value && v !== null ? pointScale.value(v) : catPos(pointCats.value.indexOf(p.x), pointCats.value.length)
    return { ...p, cx, cy: y.value(p.y), color: p.e.color }
  }),
)

// --- Lines, bands and bars ------------------------------------------------

const positions = computed(() => xs.value.map((v) => (numericX.value ? axisValue(ch.value.x_type, v) : null)))

const lines = computed(() => {
  if (ch.value.kind !== 'line') return []
  return series.value.map((e) => {
    const vals = e.s.values ?? []
    const rs = runs(vals, positions.value)
    const at = xPos.value.at
    const path = rs
      .filter((r) => r.length > 1)
      .map((r) => r.map((i, k) => `${k ? 'L' : 'M'}${at[i]!.toFixed(1)},${y.value(vals[i]!).toFixed(1)}`).join(''))
      .join('')
    let band = ''
    if (e.s.low && e.s.high) {
      const lo = e.s.low
      const hi = e.s.high
      const br = runs(lo.map((v, i) => (v != null && hi[i] != null ? v : null)), positions.value)
      band = br
        .map((r) => {
          const top = r.map((i, k) => `${k ? 'L' : 'M'}${at[i]!.toFixed(1)},${y.value(hi[i]!).toFixed(1)}`).join('')
          const bottom = [...r].reverse().map((i) => `L${at[i]!.toFixed(1)},${y.value(lo[i]!).toFixed(1)}`).join('')
          return top + bottom + 'Z'
        })
        .join('')
    }
    // A marker at each value when they are few, and always where a value stands alone.
    const few = vals.filter((v) => v != null).length <= 40
    const marks = rs.flatMap((r) => (few || r.length === 1 ? r : [])).map((i) => ({ i, cx: at[i]!, cy: y.value(vals[i]!) }))
    return { ...e, path, band, marks }
  })
})

const bars = computed(() => {
  if (ch.value.kind !== 'bar') return []
  const out: { key: string; d: string; color: string; i: number }[] = []
  const at = xPos.value.at
  const n = series.value.length
  const base = y.value(0)
  if (stacked.value) {
    const w = Math.max(2, Math.min(24, xPos.value.slot * 0.7))
    xs.value.forEach((_, i) => {
      let pos = 0
      let neg = 0
      series.value.forEach((e, k) => {
        const v = e.s.values?.[i]
        if (v == null || v === 0) return
        const from = v >= 0 ? pos : neg
        const to = from + v
        if (v >= 0) pos = to
        else neg = to
        const y0 = y.value(from)
        let y1 = y.value(to)
        // The surface gap between segments: each stops 2px short of the next.
        if (Math.abs(y1 - y0) > 3) y1 += v >= 0 ? 2 : -2
        const top = series.value.slice(k + 1).every((o) => !o.s.values?.[i] || Math.sign(o.s.values[i]!) !== Math.sign(v))
        out.push({ key: `${k}-${i}`, d: top ? barPath(at[i]! - w / 2, w, y0, y1) : rect(at[i]! - w / 2, w, y0, y1), color: e.color, i })
      })
    })
    return out
  }
  const group = Math.min(xPos.value.slot * 0.8, n * 26)
  const w = Math.max(2, Math.min(24, group / n - 2))
  series.value.forEach((e, k) => {
    ;(e.s.values ?? []).forEach((v, i) => {
      if (v == null) return
      const x = at[i]! - (n * (w + 2) - 2) / 2 + k * (w + 2)
      out.push({ key: `${k}-${i}`, d: barPath(x, w, base, y.value(v)), color: e.color, i })
    })
  })
  return out
})
const rect = (x: number, w: number, y0: number, y1: number) =>
  `M${x},${y0}V${y1}H${x + w}V${y0}Z`

// --- Reading the values ---------------------------------------------------

const active = ref<number | null>(null) // an x (line, bar) or a dot (point)
const opener = ref<HTMLAnchorElement | null>(null)

/** The note behind the active value, when it is one. */
const activePath = computed((): string => {
  const i = active.value
  if (i === null) return ''
  if (ch.value.kind === 'point') return dots.value[i]?.path ?? ''
  const paths = new Set(ch.value.series.map((s) => s.paths?.[i] ?? '').filter(Boolean))
  return paths.size === 1 ? [...paths][0]! : ''
})

const tooltip = computed(() => {
  const i = active.value
  if (i === null) return null
  if (ch.value.kind === 'point') {
    const d = dots.value[i]
    if (!d) return null
    const group = props.view.group
    const rows = [
      { label: fieldName(ch.value.x), value: xText(d.x, true), color: '' },
      { label: group ? pointYLabel.value : fieldName(yColumn(d.e.s.name)), value: fmt(d.y), color: group ? '' : d.e.color },
    ]
    if (group) rows.push({ label: fieldName(group), value: d.e.label, color: d.e.color })
    return { x: d.cx, y: d.cy, title: d.title, rows }
  }
  const rows = series.value.map((e) => ({ label: e.label, value: fmt(e.s.values?.[i]), color: e.color }))
  const s0 = ch.value.series[0]
  if (ch.value.band && s0?.low && s0.high) {
    rows.push({ label: ch.value.band.map((b) => fieldName(b)).join(' – '), value: `${fmt(s0.low[i])} – ${fmt(s0.high[i])}`, color: '' })
  }
  // The notes behind the values: a group's add up, the y fields share theirs.
  // A count says it already.
  const ns = ch.value.series.map((s) => s.n?.[i] ?? 0)
  const n = props.view.group ? ns.reduce((a, b) => a + b, 0) : Math.max(0, ...ns)
  const counted = !ch.value.y?.length
  return {
    x: xPos.value.at[i] ?? 0,
    y: TOP,
    title: xText(xs.value[i] ?? '', true),
    rows,
    notes: n > 1 && !counted ? t('chart.from_notes', { n }) : '',
  }
})

function svgX(e: PointerEvent | MouseEvent): { x: number; y: number } {
  const r = (e.currentTarget as SVGElement).closest('svg')!.getBoundingClientRect()
  return { x: e.clientX - r.left, y: e.clientY - r.top }
}

function onMove(e: PointerEvent) {
  const p = svgX(e)
  if (ch.value.kind === 'point') {
    let best = -1
    let dist = 24 // the hit area: closest within 24px
    dots.value.forEach((d, i) => {
      const dd = Math.hypot(d.cx - p.x, d.cy - p.y)
      if (dd < dist) {
        dist = dd
        best = i
      }
    })
    active.value = best >= 0 ? best : null
    return
  }
  const i = nearest(xPos.value.at, p.x)
  active.value = i >= 0 ? i : null
}

function open() {
  if (activePath.value) opener.value?.click()
}

function onKey(e: KeyboardEvent) {
  const n = ch.value.kind === 'point' ? dots.value.length : xs.value.length
  if (!n) return
  const cur = active.value
  let next: number | null = cur
  if (e.key === 'ArrowRight') next = cur === null ? 0 : Math.min(n - 1, cur + 1)
  else if (e.key === 'ArrowLeft') next = cur === null ? n - 1 : Math.max(0, cur - 1)
  else if (e.key === 'Home') next = 0
  else if (e.key === 'End') next = n - 1
  else if (e.key === 'Escape') next = null
  else if (e.key === 'Enter') return open()
  else return
  e.preventDefault()
  active.value = next
}

const tipStyle = computed(() => {
  const tp = tooltip.value
  if (!tp) return {}
  const flip = tp.x > width.value / 2
  return flip ? { right: `${width.value - tp.x + 12}px`, top: `${tp.y}px` } : { left: `${tp.x + 12}px`, top: `${tp.y}px` }
})

const summary = computed(() => t(`chart.kind.${ch.value.kind}`) + ': ' + caption.value)
const empty = computed(() => !ch.value.series.length)
</script>

<template>
  <figure
    ref="root"
    class="gosidian-chart not-prose relative my-4"
    data-chart
    :data-kind="ch.kind"
  >
    <figcaption
      v-if="ready"
      class="mb-1 text-xs text-text-muted"
    >
      {{ caption }}
    </figcaption>
    <ul
      v-if="ready && legend.length"
      class="mb-1 flex flex-wrap gap-x-4 gap-y-1 text-xs text-text-muted"
      data-chart-legend
    >
      <li
        v-for="l in legend"
        :key="l.label"
        class="inline-flex items-center gap-1.5"
      >
        <svg
          width="14"
          height="10"
          aria-hidden="true"
        >
          <line
            v-if="ch.kind === 'line'"
            x1="0"
            y1="5"
            x2="14"
            y2="5"
            :stroke="l.color"
            stroke-width="2"
            stroke-linecap="round"
          />
          <circle
            v-else-if="ch.kind === 'point'"
            cx="7"
            cy="5"
            r="4"
            :fill="l.color"
          />
          <rect
            v-else
            x="2"
            y="0"
            width="10"
            height="10"
            rx="2"
            :fill="l.color"
          />
        </svg>
        <span class="text-text">{{ l.label }}</span>
      </li>
    </ul>
    <p
      v-if="empty"
      class="text-sm text-text-muted"
    >
      {{ ready ? t('chart.no_values') : '' }}
    </p>
    <svg
      v-else
      :width="width"
      :height="H"
      :viewBox="`0 0 ${width} ${H}`"
      class="block max-w-full select-none focus-visible:ring-2 focus-visible:ring-focus rounded"
      role="img"
      :aria-label="ready ? summary : ''"
      tabindex="0"
      @keydown="onKey"
      @blur="active = null"
    >
      <!-- Grid and axes: hairlines, one step off the surface. -->
      <g
        class="text-text-muted"
        font-size="11"
      >
        <g
          v-for="(v, k) in yDomain.ticks"
          :key="'y' + k"
        >
          <line
            :x1="left"
            :x2="width - right"
            :y1="y(v)"
            :y2="y(v)"
            :stroke="v === 0 ? 'rgb(var(--color-border-strong))' : 'rgb(var(--color-border))'"
            stroke-width="1"
            shape-rendering="crispEdges"
          />
          <text
            :x="left - 6"
            :y="y(v)"
            text-anchor="end"
            dominant-baseline="middle"
            fill="currentColor"
            class="tabular-nums"
          >{{ yLabels[k] }}</text>
        </g>
        <text
          v-for="(tk, k) in xTicks"
          :key="'x' + k"
          :x="tk.x"
          :y="H - 8"
          :text-anchor="tickAnchor(tk.x)"
          fill="currentColor"
          class="tabular-nums"
        >{{ tk.label }}</text>
      </g>

      <!-- Bands, then lines and their markers. -->
      <g v-if="ch.kind === 'line'">
        <path
          v-for="l in lines.filter((l) => l.band)"
          :key="'b' + l.i"
          :d="l.band"
          :fill="l.color"
          fill-opacity="0.12"
        />
        <path
          v-for="l in lines"
          :key="'l' + l.i"
          :d="l.path"
          fill="none"
          :stroke="l.color"
          stroke-width="2"
          stroke-linejoin="round"
          stroke-linecap="round"
          data-chart-line
        />
        <g
          v-for="l in lines"
          :key="'m' + l.i"
        >
          <circle
            v-for="m in l.marks"
            :key="m.i"
            :cx="m.cx"
            :cy="m.cy"
            :r="active === m.i ? 5 : 3.5"
            :fill="l.color"
            stroke="rgb(var(--color-bg))"
            stroke-width="2"
          />
        </g>
        <text
          v-for="e in endLabels"
          :key="'e' + e.label"
          :x="xPos.at[e.i]! + 8"
          :y="e.y"
          dominant-baseline="middle"
          font-size="11"
          fill="rgb(var(--color-text))"
        >{{ e.label }}</text>
      </g>

      <g v-else-if="ch.kind === 'bar'">
        <path
          v-for="b in bars"
          :key="b.key"
          :d="b.d"
          :fill="b.color"
          :fill-opacity="active === null || active === b.i ? 1 : 0.55"
          data-chart-bar
        />
      </g>

      <g v-else>
        <circle
          v-for="(d, k) in dots"
          :key="d.path + k"
          :cx="d.cx"
          :cy="d.cy"
          :r="active === k ? 6 : 4"
          :fill="d.color"
          stroke="rgb(var(--color-bg))"
          stroke-width="2"
          data-chart-point
        />
      </g>

      <!-- The crosshair finds the x. -->
      <line
        v-if="active !== null && ch.kind !== 'point' && tooltip"
        :x1="tooltip.x"
        :x2="tooltip.x"
        :y1="TOP"
        :y2="H - BOTTOM"
        stroke="rgb(var(--color-border-strong))"
        stroke-width="1"
        shape-rendering="crispEdges"
        pointer-events="none"
      />
      <rect
        :x="left"
        :y="0"
        :width="Math.max(0, width - right - left)"
        :height="H - BOTTOM + 4"
        fill="transparent"
        :class="activePath ? 'cursor-pointer' : ''"
        data-chart-hit
        @pointermove="onMove"
        @pointerleave="active = null"
        @click="open"
      />
    </svg>
    <a
      ref="opener"
      class="sr-only"
      tabindex="-1"
      aria-hidden="true"
      :href="activePath ? noteHref(activePath) : undefined"
      :data-preview-path="activePath || undefined"
    />
    <div
      v-if="tooltip && ready"
      class="gosidian-chart__tip pointer-events-none absolute z-10 border border-border bg-bg-elevated px-3 py-2 text-xs"
      :style="tipStyle"
      role="status"
      data-chart-tooltip
    >
      <p class="mb-1 font-medium text-text">
        {{ tooltip.title }}
      </p>
      <p
        v-for="(r, k) in tooltip.rows"
        :key="k"
        class="flex items-center gap-2"
      >
        <svg
          v-if="r.color"
          width="10"
          height="4"
          aria-hidden="true"
        ><line
          x1="0"
          y1="2"
          x2="10"
          y2="2"
          :stroke="r.color"
          stroke-width="2"
          stroke-linecap="round"
        /></svg>
        <span class="font-semibold tabular-nums text-text">{{ r.value }}</span>
        <span class="truncate text-text-muted">{{ r.label }}</span>
      </p>
      <p
        v-if="'notes' in tooltip && tooltip.notes"
        class="mt-1 text-text-muted"
      >
        {{ tooltip.notes }}
      </p>
      <p
        v-if="activePath"
        class="mt-1 text-text-muted"
      >
        {{ t('chart.open_note') }}
      </p>
    </div>
    <p
      v-if="ready && (view.total > ch.notes || ch.skipped)"
      class="mt-1 text-xs text-text-muted"
      data-chart-note
    >
      <span v-if="view.total > ch.notes">{{ t('chart.drawn_from', { n: ch.notes, total: view.total }) }}</span>
      <span v-if="view.total > ch.notes && ch.skipped"> · </span>
      <span v-if="ch.skipped">{{ t('chart.skipped', { n: ch.skipped, field: fieldName(ch.x) }, ch.skipped) }}</span>
    </p>
    <details
      v-if="ready && !empty"
      class="mt-1 text-xs"
      data-chart-table
    >
      <summary class="cursor-pointer text-text-muted">
        {{ t('chart.table') }}
      </summary>
      <div class="mt-2 max-h-72 overflow-auto">
        <table class="w-full text-left tabular-nums">
          <thead>
            <tr class="text-text-muted">
              <th
                v-if="ch.kind === 'point'"
                class="pr-3 font-medium"
              >
                {{ t('chart.note') }}
              </th>
              <th class="pr-3 font-medium">
                {{ fieldName(ch.x) }}
              </th>
              <template v-if="ch.kind === 'point'">
                <th class="pr-3 font-medium">
                  {{ pointYLabel }}
                </th>
                <th
                  v-if="series.length > 1"
                  class="pr-3 font-medium"
                >
                  {{ view.group ? fieldName(view.group) : t('chart.series') }}
                </th>
              </template>
              <template v-else>
                <th
                  v-for="e in series"
                  :key="e.i"
                  class="pr-3 font-medium"
                >
                  {{ e.label }}
                </th>
                <th
                  v-for="b in ch.band ?? []"
                  :key="b.name"
                  class="pr-3 font-medium"
                >
                  {{ fieldName(b) }}
                </th>
              </template>
            </tr>
          </thead>
          <tbody v-if="ch.kind === 'point'">
            <tr
              v-for="(d, k) in dots"
              :key="k"
            >
              <td class="pr-3">
                <a
                  class="wikilink"
                  :href="noteHref(d.path)"
                  :data-preview-path="d.path"
                >{{ d.title }}</a>
              </td>
              <td class="pr-3">
                {{ xText(d.x) }}
              </td>
              <td class="pr-3">
                {{ fmt(d.y) }}
              </td>
              <td
                v-if="series.length > 1"
                class="pr-3"
              >
                {{ d.e.label }}
              </td>
            </tr>
          </tbody>
          <tbody v-else>
            <tr
              v-for="(xv, i) in xs"
              :key="i"
            >
              <td class="pr-3">
                {{ xText(xv) }}
              </td>
              <td
                v-for="e in series"
                :key="e.i"
                class="pr-3"
              >
                {{ fmt(e.s.values?.[i]) }}
              </td>
              <template v-if="ch.band">
                <td class="pr-3">
                  {{ fmt(ch.series[0]?.low?.[i]) }}
                </td>
                <td class="pr-3">
                  {{ fmt(ch.series[0]?.high?.[i]) }}
                </td>
              </template>
            </tr>
          </tbody>
        </table>
      </div>
    </details>
  </figure>
</template>

<style>
/* The colours of a chart's series (IMP-171): the eight of a categorical
   palette checked for colour blindness, stepped for a dark preset, and
   for a light one below. Here, not in the tokens: the first load does not
   carry them. */
.gosidian-chart {
  --chart-1: #3987e5;
  --chart-2: #d95926;
  --chart-3: #199e70;
  --chart-4: #c98500;
  --chart-5: #d55181;
  --chart-6: #0ca30c;
  --chart-7: #9085e9;
  --chart-8: #e66767;
}
/* The tooltip's sizes and the drawing's focus, here too: Tailwind would
   add classes only the chart uses to the first load's stylesheet (it reads
   every word of the sources, comments too). */
.gosidian-chart svg[role='img'] {
  outline: none;
}
.gosidian-chart__tip {
  min-width: 9rem;
  max-width: 16rem;
  border-radius: var(--radius-md);
  box-shadow: var(--shadow-md);
}
[data-preset='catppuccin-latte'] .gosidian-chart,
[data-preset='solarized-light'] .gosidian-chart {
  --chart-1: #2a78d6;
  --chart-2: #eb6834;
  --chart-3: #1baf7a;
  --chart-4: #eda100;
  --chart-5: #e87ba4;
  --chart-6: #008300;
  --chart-7: #6250d6;
  --chart-8: #e34948;
}
</style>
