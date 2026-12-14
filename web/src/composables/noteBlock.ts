/**
 * A fenced block of a note, by its info string's first word (```gesto):
 * what an app of the bridge block/1 reads and saves (IMP-260,
 * docs/plugins.md). Fences as CommonMark reads them: three or more
 * backticks or tildes, indented at most three spaces; a block closes on a
 * fence of the same character at least as long, and without one runs to
 * the end of the note.
 */

export interface NoteBlock {
  /** The block's content, its lines as they are, without the fences. */
  content: string
  /** Where the content starts and ends in the note's text. */
  start: number
  end: number
  /** The opening fence's line, and its character and length. */
  open: { from: number; to: number; char: string; length: number; info: string; indent: string }
  /** The closing fence's line, when there is one. */
  close: { from: number; to: number } | null
}

const FENCE = /^( {0,3})(`{3,}|~{3,})(.*)$/

interface Line {
  text: string
  from: number
  /** Where the next line starts: after this one's line break. */
  next: number
}

function lines(text: string): Line[] {
  const out: Line[] = []
  let from = 0
  while (from < text.length) {
    const nl = text.indexOf('\n', from)
    const end = nl < 0 ? text.length : nl
    const body = text.slice(from, end).replace(/\r$/, '')
    out.push({ text: body, from, next: nl < 0 ? text.length : nl + 1 })
    from = nl < 0 ? text.length : nl + 1
  }
  return out
}

/** opening reads a line as an opening fence, or null. */
function opening(line: string) {
  const m = FENCE.exec(line)
  if (!m) return null
  const [, indent = '', fence = '', rest = ''] = m
  const char = fence[0] ?? '`'
  // A backtick fence's info string has no backticks.
  if (char === '`' && rest.includes('`')) return null
  return { indent, char, length: fence.length, info: rest.trim() }
}

/** closes says whether a line closes a fence of that character and length. */
function closes(line: string, char: string, length: number): boolean {
  const m = /^ {0,3}(`{3,}|~{3,})[ \t]*$/.exec(line)
  return !!m && m[1]![0] === char && m[1]!.length >= length
}

/** findBlock is the first block whose info string starts with name, or null. */
export function findBlock(text: string, name: string): NoteBlock | null {
  const all = lines(text)
  for (let i = 0; i < all.length; i++) {
    const o = opening(all[i]!.text)
    if (!o) continue
    let j = i + 1
    while (j < all.length && !closes(all[j]!.text, o.char, o.length)) j++
    const ours = o.info.split(/\s+/)[0] === name
    if (ours) {
      const start = all[i]!.next
      const end = j < all.length ? all[j]!.from : text.length
      return {
        content: text.slice(start, end),
        start,
        end,
        open: { from: all[i]!.from, to: all[i]!.next, char: o.char, length: o.length, info: o.info, indent: o.indent },
        close: j < all.length ? { from: all[j]!.from, to: all[j]!.next } : null,
      }
    }
    i = j // the rest of another block is its content, not fences
  }
  return null
}

/** fenceFor is the shortest fence of char, at least `min` long, that no
 *  line of content closes. */
function fenceFor(content: string, char: string, min: number): string {
  let length = min
  for (const l of lines(content)) {
    const m = /^ {0,3}(`{3,}|~{3,})[ \t]*$/.exec(l.text)
    if (m && m[1]![0] === char) length = Math.max(length, m[1]!.length + 1)
  }
  return char.repeat(length)
}

/** replaceBlock puts content in the first block of name, or a new one at
 *  the end of the note; the fences get longer when a line of content would
 *  close them. The rest of the note stays as it is. */
export function replaceBlock(text: string, name: string, content: string): string {
  const body = content === '' || content.endsWith('\n') ? content : content + '\n'
  const b = findBlock(text, name)
  if (!b) {
    const fence = fenceFor(body, '`', 3)
    const before = text === '' || text.endsWith('\n\n') ? text : text.endsWith('\n') ? text + '\n' : text + '\n\n'
    return `${before}${fence}${name}\n${body}${fence}\n`
  }
  const fence = fenceFor(body, b.open.char, b.open.length)
  const kept = text.slice(b.open.from, b.open.to)
  const head =
    fence.length === b.open.length
      ? kept.endsWith('\n')
        ? kept
        : kept + '\n'
      : `${b.open.indent}${fence}${b.open.info}\n`
  const tail = b.close
    ? fence.length === b.open.length
      ? text.slice(b.close.from, b.close.to)
      : `${b.open.indent}${fence}\n`
    : `${b.open.indent}${fence}\n`
  const after = b.close ? text.slice(b.close.to) : ''
  // A closing fence at the very end without a line break keeps none.
  const close = b.close && b.close.to === text.length && !text.endsWith('\n') ? tail.replace(/\n$/, '') : tail
  return text.slice(0, b.open.from) + head + body + close + after
}
