/**
 * The ```calendar blocks of a note's text (IMP-240): found and written as
 * every fenced block is (fencedBlocks), and the comments of their YAML.
 */
import { Lexer } from 'yaml'

export { findFencedBlocks, linkTarget, writeFencedBlock, type FencedBlock } from './fencedBlocks'

/**
 * Whether YAML has a comment, which the editor's full form does not keep:
 * a token of YAML's own lexer, so a # inside a string or a block of text
 * is none.
 */
export function hasComment(yaml: string): boolean {
  for (const token of new Lexer().lex(yaml)) if (token.startsWith('#')) return true
  return false
}
