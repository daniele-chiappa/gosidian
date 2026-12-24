import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { runStateOf, type RunDetail, type StepView } from '@/api/pipelines'
import { useExtraCatalog } from '@/composables/useExtraCatalog'
import { useDiagramLabels } from './diagramLabels'

/**
 * The words of the pipeline editor and of a run: the drawing's, with those
 * of a choice's exits (IMP-187) and of a skipped step, from a catalogue the
 * first load leaves out.
 */
export function usePipelineWords() {
  const { t } = useI18n()
  const { ready } = useExtraCatalog('pipeline')
  const drawing = useDiagramLabels().pipeline
  const labels = computed(() => {
    // Until its catalogue is in, the package's own words.
    if (!ready.value) return drawing.value
    const k = (key: string) => t(`pipeline.${key}`)
    return {
      ...drawing.value,
      exits: k('exits'),
      exitCase: (n: number) => t('pipeline.exit_case', { n }),
      exitFallback: k('exit_fallback'),
      exitTaken: k('exit_taken'),
      exitName: k('exit_name'),
      exitWhen: k('exit_when'),
      exitUp: k('exit_up'),
      exitDown: k('exit_down'),
      exitRemove: k('exit_remove'),
      exitInUse: k('exit_in_use'),
      exitLeads: k('exit_leads'),
      exitEnds: k('exit_ends'),
      exitTo: k('exit_to'),
      exitConnect: k('exit_connect'),
      addExit: k('add_exit'),
      addFallback: k('add_fallback'),
      exitsHint: k('exits_hint'),
    }
  })
  /** What a step says beside its status: why it was skipped, or the exit a choice took. */
  function stepNote(s: StepView): string {
    if (!ready.value) return ''
    if (s.use === 'choice' && s.status === 'done') {
      return t('pipeline.took', { exit: (s.output as { exit?: string } | undefined)?.exit ?? '' })
    }
    if (!s.skip) return ''
    const { reason, choice, taken, after } = s.skip
    return t(`pipeline.skipped.${reason}`, { choice, taken, after: after?.join(', ') })
  }
  /** A run as the drawing reads it, each step with its note. */
  function runState(d: RunDetail) {
    const run = runStateOf(d)
    const notes = new Map(d.steps.map((s) => [s.name, stepNote(s)]))
    return {
      ...run,
      steps: Object.fromEntries(
        Object.entries(run.steps).map(([id, s]) => [id, { ...s, note: notes.get(id) }]),
      ),
    }
  }
  return { labels, stepNote, runState }
}
