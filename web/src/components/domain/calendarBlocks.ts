/**
 * The ```calendar blocks of a note's text, as the server finds them
 * (parser.FindFenced, IMP-240): a fence of three or more backticks or
 * tildes, up to three spaces in, whose info string is `calendar`, closed
 * by a fence of the same character at least as long. A fence inside
 * another fence is that fence's text, and a block never closed is none.
 */
import { Lexer } from 'yaml'

/** A block: where it is in the text, and its YAML. */
export interface FencedBlock {
  /** The offset of its opening fence. */
  start: number
  /** The offset after its closing fence's line. */
  end: number
  /** Where its text starts and ends: after the opening line, at the closing one. */
  inner: number
  innerEnd: number
  /** Its 1-based line, the opening fence's. */
  line: number
  source: string
}

const fenceRe = /^ {0,3}(`{3,}|~{3,})\s*([^`\s]*)/

/** The blocks of text whose info string is lang, in order. */
export function findFencedBlocks(text: string, lang = 'calendar'): FencedBlock[] {
  const out: FencedBlock[] = []
  let fence = ''
  let cur: { start: number; inner: number; line: number } | null = null
  let off = 0
  let lineNo = 0
  while (off < text.length) {
    const nl = text.indexOf('\n', off)
    const end = nl < 0 ? text.length : nl + 1
    lineNo++
    const line = text.slice(off, end).replace(/[\r\n]+$/, '')
    const m = fenceRe.exec(line)
    if (!fence && m) {
      fence = m[1]!
      if (m[2] === lang) cur = { start: off, inner: end, line: lineNo }
    } else if (fence && m && m[2] === '' && m[1]![0] === fence[0] && m[1]!.length >= fence.length) {
      if (cur) {
        out.push({ ...cur, end, innerEnd: off, source: text.slice(cur.inner, off) })
        cur = null
      }
      fence = ''
    }
    off = end
  }
  return out
}

/** text with yaml in place of block's text, its fences as they were. */
export function writeFencedBlock(text: string, block: FencedBlock, yaml: string): string {
  const body = yaml === '' || yaml.endsWith('\n') ? yaml : `${yaml}\n`
  return text.slice(0, block.inner) + body + text.slice(block.innerEnd)
}

/**
 * Whether YAML has a comment, which the editor's full form does not keep:
 * a token of YAML's own lexer, so a # inside a string or a block of text
 * is none.
 */
export function hasComment(yaml: string): boolean {
  for (const token of new Lexer().lex(yaml)) if (token.startsWith('#')) return true
  return false
}

/**
 * The target of a [[link]], as the server keys the notes the links of a
 * note's calendars resolve to: the text between the brackets, `\|` read
 * as `|`, up to the alias, trimmed (parser.parseWikiLinkInner).
 */
export function linkTarget(link: string): string | null {
  if (!link.startsWith('[[') || !link.endsWith(']]')) return null
  const inner = link.slice(2, -2).replaceAll('\\|', '|')
  const target = inner.split('|')[0]!.trim()
  return target || null
}
