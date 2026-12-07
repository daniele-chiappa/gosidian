import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'
import itUI from '@catalogs/ui.it.json'
import type { ViewData } from '@/api/preview'
import ViewChart from '@/components/views/ViewChart.vue'

const days = ['2026-12-01', '2026-12-02', '2026-12-04', '2026-12-05']

function lineView(): ViewData {
  return {
    as: 'chart',
    total: 5,
    chart: {
      kind: 'line',
      x_type: 'date',
      x: { name: 'date' },
      y: [{ name: 'sleep_min' }, { name: 'readiness', label: 'Readiness' }],
      aggregate: 'avg',
      xs: days,
      series: [
        { name: 'sleep_min', values: [480, null, 470, 510], n: [1, 1, 1, 1], paths: days.map((d) => `p/days/${d}.md`) },
        { name: 'readiness', values: [90, 85, 92, 94], n: [1, 1, 1, 1], paths: days.map((d) => `p/days/${d}.md`) },
      ],
      notes: 5,
      skipped: 1,
    },
  }
}

async function mountChart(view: ViewData, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en: enUI, it: itUI } })
  const w = mount(ViewChart, { props: { view }, global: { plugins: [i18n] }, attachTo: document.body })
  // The chart's own catalogue loads on its own time.
  await vi.waitFor(() => expect(w.find('figcaption').exists()).toBe(true), { timeout: 5000 })
  await flushPromises()
  return w
}

describe('ViewChart (IMP-171)', () => {
  it('draws a line of each y, broken where a value or days are missing, with its legend and caption', async () => {
    const w = await mountChart(lineView())
    expect(w.find('figcaption').text()).toBe('Sleep min, Readiness by Date')
    expect(w.findAll('[data-chart-legend] li').map((l) => l.text())).toEqual(['Sleep min', 'Readiness'])
    const [sleep, readiness] = w.findAll('[data-chart-line]').map((p) => p.attributes('d') ?? '')
    // The first night stands alone (a marker), then a line; readiness breaks at the missing 3rd.
    expect(sleep!.split('M').length - 1).toBe(1)
    expect(readiness!.split('M').length - 1).toBe(2)
    expect(w.find('[data-chart-note]').text()).toBe('one note without Date left out')
    w.unmount()
  })

  it('reads the values at an x with the pointer, and the keys open the note behind them', async () => {
    const w = await mountChart(lineView())
    const hit = w.find('[data-chart-hit]')
    await hit.trigger('pointermove', { clientX: 630, clientY: 50 })
    const tip = w.find('[data-chart-tooltip]')
    expect(tip.exists()).toBe(true)
    expect(tip.text()).toContain('510')
    expect(tip.text()).toContain('94')
    expect(tip.text()).toContain('Click or Enter: open the note')
    await hit.trigger('pointerleave')
    expect(w.find('[data-chart-tooltip]').exists()).toBe(false)

    const svg = w.find('svg[role="img"]')
    await svg.trigger('keydown', { key: 'ArrowRight' })
    expect(w.find('[data-chart-tooltip]').text()).toContain('480')
    const opener = w.find('a[data-preview-path]')
    expect(opener.attributes('data-preview-path')).toBe('p/days/2026-12-01.md')
    const clicked = vi.fn()
    opener.element.addEventListener('click', (e) => {
      e.preventDefault()
      clicked((e.currentTarget as HTMLElement).getAttribute('data-preview-path'))
    })
    await svg.trigger('keydown', { key: 'Enter' })
    expect(clicked).toHaveBeenCalledWith('p/days/2026-12-01.md')
    w.unmount()
  })

  it('stacks the bars of the groups, in the colour of each option', async () => {
    const w = await mountChart({
      as: 'chart',
      total: 3,
      group: { name: 'status', type: 'select', options: ['open', 'in-progress', 'done'] },
      chart: {
        kind: 'bar',
        x_type: 'category',
        x: { name: 'priority', type: 'select', options: ['low', 'medium', 'high'] },
        aggregate: 'count',
        xs: ['low', 'high'],
        series: [
          { name: 'open', values: [1, 1], n: [1, 1] },
          { name: 'done', values: [1, null], n: [1, 0] },
        ],
        notes: 3,
      },
    })
    const bars = w.findAll('[data-chart-bar]')
    expect(bars).toHaveLength(3)
    // done keeps the colour of its option, the third, whatever is missing.
    expect(bars.map((b) => b.attributes('fill'))).toContain('var(--chart-3)')
    expect(w.find('figcaption').text()).toBe('Notes by Priority')
    w.unmount()
  })

  it('draws a point of each note, and its table links the notes', async () => {
    const w = await mountChart({
      as: 'chart',
      total: 3,
      chart: {
        kind: 'point',
        x_type: 'number',
        x: { name: 'sleep_min' },
        y: [{ name: 'readiness' }],
        series: [
          {
            name: 'readiness',
            points: [
              { x: '480', y: 90, path: 'p/days/a.md', title: 'A' },
              { x: '510', y: 94, path: 'p/days/b.md', title: 'B' },
            ],
          },
        ],
        notes: 3,
      },
    })
    expect(w.findAll('[data-chart-point]')).toHaveLength(2)
    expect(w.find('[data-chart-legend]').exists()).toBe(false)
    const links = w.findAll('[data-chart-table] a.wikilink')
    expect(links.map((a) => a.attributes('data-preview-path'))).toEqual(['p/days/a.md', 'p/days/b.md'])
    w.unmount()
  })

  it('has a table of the values, in the reader language', async () => {
    const w = await mountChart(lineView(), 'it')
    expect(w.find('figcaption').text()).toBe('Sleep min, Readiness per Date')
    const table = w.find('[data-chart-table]')
    expect(table.find('summary').text()).toBe('Tabella')
    const rows = table.findAll('tbody tr')
    expect(rows).toHaveLength(4)
    expect(rows[1]!.text()).toContain('—')
    w.unmount()
  })

  it('says when there is nothing to draw', async () => {
    const view = lineView()
    view.chart!.series = []
    const w = await mountChart(view)
    expect(w.text()).toContain('No values to draw.')
    expect(w.find('svg[role="img"]').exists()).toBe(false)
    w.unmount()
  })
})
