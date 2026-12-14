import { beforeEach, describe, expect, it } from 'vitest'
import { blockSeen, dropBlock, forgetBlocks, liveBlock, pickBlock, registerBlock } from '@/composables/inlineLive'

// One app block runs at a time inside the notes (IMP-263): the one clicked
// last while it shows, else the one running while it shows, else the most
// visible; none off screen.

describe('the block that runs', () => {
  beforeEach(() => forgetBlocks())

  it('starts the most visible one, keeps it while it shows, and stops it off screen', () => {
    const a = registerBlock()
    const b = registerBlock()
    expect(liveBlock.value).toBeNull()
    blockSeen(a, 0.25)
    blockSeen(b, 1)
    expect(liveBlock.value).toBe(a)
    // Already running and still on screen: no switch for one more visible.
    blockSeen(a, 0.5)
    expect(liveBlock.value).toBe(a)
    blockSeen(a, 0)
    expect(liveBlock.value).toBe(b)
    blockSeen(b, 0)
    expect(liveBlock.value).toBeNull()
  })

  it('runs the one clicked while it shows', () => {
    const a = registerBlock()
    const b = registerBlock()
    blockSeen(a, 1)
    blockSeen(b, 0.5)
    expect(liveBlock.value).toBe(a)
    pickBlock(b)
    expect(liveBlock.value).toBe(b)
    // a more visible does not take it back.
    blockSeen(a, 1)
    expect(liveBlock.value).toBe(b)
    pickBlock(a)
    expect(liveBlock.value).toBe(a)
  })

  it('lets another run when the running one goes', () => {
    const a = registerBlock()
    const b = registerBlock()
    blockSeen(a, 1)
    blockSeen(b, 0.5)
    dropBlock(a)
    expect(liveBlock.value).toBe(b)
    dropBlock(b)
    expect(liveBlock.value).toBeNull()
  })
})
