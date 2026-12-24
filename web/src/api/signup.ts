import client from './client'
import { serverError } from './errors'

/**
 * POST /api/v1/signup — redeems an invite (BUG-099): creates a member
 * account, which then signs in like any other; the response carries no
 * session.
 */
export async function signup(username: string, password: string, invite: string): Promise<void> {
  await client.post('/signup', { username, password, invite })
}

/** True when the server refused the invite itself: unknown, used or expired. */
export function isInvalidInvite(e: unknown): boolean {
  return serverError(e).code === 'auth.invite_invalid'
}
