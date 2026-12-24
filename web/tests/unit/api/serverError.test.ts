import { describe, expect, it } from 'vitest'
import { HttpError } from '@/api/httpError'
import { serverError } from '@/api/errors'

const refused = (status: number, data: unknown) => new HttpError('no', { status, data, headers: {} })
const NOTHING = { code: '', message: '', details: {} }

describe('serverError', () => {
  it("reads the server's envelope", () => {
    const error = { code: 'views.invalid', message: 'due: not a date', details: { problems: [{ message: 'due' }] } }
    expect(serverError(refused(422, { error }))).toEqual({ status: 422, ...error })
  })

  it('says nothing for an answer that is not an envelope, a failed network and another error', () => {
    for (const data of [null, undefined, '', '<html>', new ArrayBuffer(2), {}, { error: null }, { error: { code: 1, message: {}, details: null } }])
      expect(serverError(refused(502, data))).toEqual({ status: 502, ...NOTHING })
    for (const e of [new HttpError('down', undefined, 'ERR_NETWORK'), new Error('x'), 'x', null, undefined])
      expect(serverError(e)).toEqual({ status: 0, ...NOTHING })
  })
})
