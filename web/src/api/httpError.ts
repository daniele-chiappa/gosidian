/**
 * The error of a request of the API client: the answer, when there was one,
 * rides along as `response`. A module of its own, so the tests that mock the
 * client keep the error the views read.
 */

/** A request's answer: the body read, the status, the headers by their lowercase names. */
export interface ApiResponse<T = unknown> {
  data: T
  status: number
  headers: Record<string, string>
}

export class HttpError extends Error {
  readonly isHttpError = true
  /** The answer of a status the request did not accept; none when the network failed or the request was cancelled. */
  readonly response?: ApiResponse
  /** ERR_BAD_REQUEST (4xx), ERR_BAD_RESPONSE (5xx), ERR_NETWORK or ERR_CANCELED. */
  readonly code?: string
  /** The method and the address relative to /api/v1, as the call gave it. */
  readonly config?: { method: string; url: string }

  constructor(
    message: string,
    response?: ApiResponse,
    code?: string,
    config?: { method: string; url: string },
  ) {
    super(message)
    this.name = 'HttpError'
    this.response = response
    this.code = code
    this.config = config
  }
}

/** True for an error of the API client, with or without an answer. */
export function isHttpError(e: unknown): e is HttpError {
  return (e as HttpError | null)?.isHttpError === true
}

/** True for a request its signal cancelled. */
export function isCanceled(e: unknown): boolean {
  return (
    (isHttpError(e) && e.code === 'ERR_CANCELED') ||
    (e instanceof DOMException && e.name === 'AbortError')
  )
}
