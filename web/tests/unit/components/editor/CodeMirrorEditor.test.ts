import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enUI from '@catalogs/ui.en.json'
vi.mock('@/api/attach', () => ({ attachFile: vi.fn() }))
import { attachFile } from '@/api/attach'
import CodeMirrorEditor from '@/components/editor/CodeMirrorEditor.vue'

const i18n = () => createI18n({ legacy: false, locale: 'en', messages: { en: enUI } })

describe('CodeMirrorEditor, its name (IMP-220, F-11)', () => {
  it('gives the text field the label, and follows a new one', async () => {
    const w = mount(CodeMirrorEditor, {
      props: { modelValue: '# A', label: 'Text of Alpha' },
      global: { plugins: [i18n()] },
      attachTo: document.body,
    })
    const content = () => w.find('.cm-content')
    expect(content().attributes('role')).toBe('textbox')
    expect(content().attributes('aria-label')).toBe('Text of Alpha')
    await w.setProps({ label: 'Text of Beta' })
    expect(content().attributes('aria-label')).toBe('Text of Beta')
    w.unmount()
  })

  it('has no name of its own without a label', () => {
    const w = mount(CodeMirrorEditor, {
      props: { modelValue: '' },
      global: { plugins: [i18n()] },
      attachTo: document.body,
    })
    expect(w.find('.cm-content').attributes('aria-label')).toBeUndefined()
    w.unmount()
  })
})

describe('CodeMirrorEditor, pasted images', () => {
  // A paste of one file, as a screenshot comes: always image.png.
  function paste(el: Element) {
    const file = new File(['x'], 'image.png', { type: 'image/png' })
    const ev = new Event('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(ev, 'clipboardData', { value: { items: [{ kind: 'file', getAsFile: () => file }] } })
    el.dispatchEvent(ev)
  }

  it('puts each upload where it was pasted, though both are image.png', async () => {
    const replies: ((v: { markdown: string }) => void)[] = []
    vi.mocked(attachFile).mockImplementation(() => new Promise((r) => replies.push(r as (v: { markdown: string }) => void)) as never)
    const w = mount(CodeMirrorEditor, {
      props: { modelValue: '', project: 'p' },
      global: { plugins: [i18n()] },
      attachTo: document.body,
    })
    const content = w.find('.cm-content').element
    paste(content)
    paste(content)
    expect(replies).toHaveLength(2)
    // In the order pasted: the first one done took the last placeholder.
    replies[0]!({ markdown: '![first](a.png)' })
    await flushPromises()
    replies[1]!({ markdown: '![second](b.png)' })
    await flushPromises()
    const text = (w.emitted('update:modelValue')!.at(-1) as [string])[0]
    expect(text.indexOf('![first](a.png)')).toBeLessThan(text.indexOf('![second](b.png)'))
    expect(text).not.toContain('uploading')
    w.unmount()
  })
})
