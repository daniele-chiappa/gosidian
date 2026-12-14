/**
 * Pinia auth store. Holds the SPA Bearer token + the redacted user
 * view returned by /api/v1/login. Persisted via
 * pinia-plugin-persistedstate so a refresh keeps the user logged in.
 *
 * The actions deliberately do NOT use the API `client` — client.ts
 * imports this store for the Bearer token, and a back-import would
 * create a cycle. Login/refresh use a tiny fetch helper inline; the
 * rest of the codebase uses the client.
 */
import { defineStore } from 'pinia'

export type Role = 'owner' | 'member' | 'guest'

export interface User {
  id: string
  username: string
  role: Role
  totp_enrolled?: boolean
  /** Unused recovery codes; absent when two-factor is not enrolled. */
  recovery_codes_remaining?: number
  /** Unused codes of a set from before v2.178.12 remain (IMP-250). */
  recovery_codes_older?: boolean
  /** "ldap" when the directory owns the password: no change here. */
  auth_source?: string
}

interface AuthState {
  token: string
  expiresAt: string
  hardExpiry: string
  /** When expiresAt arrived, in ms on this browser's clock: the start of the
   *  window useSessionRenewal halves (BUG-143). 0 when unknown. */
  renewedAt: number
  /** The longest this session lasts (hard_expiry less the time of the
   *  login), in ms: how long a draft kept in the browser lives (BUG-142).
   *  0 when unknown. */
  maxSessionMs: number
  /** Set when a request found the session over (the API client's 401), until
   *  the next login: the login page says so (BUG-142). Not in the address,
   *  which the workspace rewrites; persisted, so a reload keeps it. */
  sessionEnded: boolean
  user: User | null
  /** Set when login reports the effective policy mandates TOTP but no secret
   *  is enrolled yet — the AppShell forces the enrolment interstitial. */
  enrollmentRequired: boolean
  /** Set while the password is one the owner chose (an account created or
   *  reset from Admin): the AppShell forces the change before anything else
   *  (IMP-063). */
  passwordChangeRequired: boolean
  /** Set when the login consumed a recovery code instead of a TOTP: the
   *  AppShell shows a one-time notice until dismissed (persisted, so a reload
   *  does not swallow it). */
  recoveryCodeUsed: boolean
  /** True when the server runs read-only anonymous access (open mode) and we
   *  have no token: the shell renders read-only as a guest. Derived from
   *  /version at boot; deliberately NOT persisted. See BUG-018. */
  openMode: boolean
}

interface LoginResponse {
  token: string
  expires_at: string
  hard_expiry: string
  user: User
  totp_enrollment_required?: boolean
  password_change_required?: boolean
  recovery_code_used?: boolean
}

interface RefreshResponse {
  token: string
  expires_at: string
  hard_expiry: string
}

interface ErrorBody {
  error?: { code?: string; message?: string }
}

async function postJson<T>(path: string, body: object, token?: string): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (token) headers['Authorization'] = `Bearer ${token}`
  const res = await fetch(`/api/v1${path}`, {
    method: 'POST',
    headers,
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    const data = (await res.json().catch(() => ({}))) as ErrorBody
    // The status rides along, for describeError (IMP-155).
    throw Object.assign(new Error(data.error?.message ?? `HTTP ${res.status}`), {
      status: res.status,
      code: data.error?.code,
    })
  }
  return (await res.json()) as T
}

/** Settles once the boot knows whether the server runs open mode (main.ts).
 *  app.use(router) starts the first navigation before that answer, and its
 *  guard sent the open mode's guest to the login page: it waits for this. */
let openModeSettled: () => void = () => {}
export const openModeKnown = new Promise<void>((resolve) => (openModeSettled = resolve))
export function settleOpenMode() {
  openModeSettled()
}

export const useAuthStore = defineStore('auth', {
  state: (): AuthState => ({
    token: '',
    expiresAt: '',
    hardExpiry: '',
    renewedAt: 0,
    maxSessionMs: 0,
    sessionEnded: false,
    user: null,
    enrollmentRequired: false,
    passwordChangeRequired: false,
    recoveryCodeUsed: false,
    openMode: false,
  }),

  getters: {
    isAuthenticated: (s) => Boolean(s.token && s.user),
    /** Token-less read-only guest session admitted by the server's open mode. */
    isAnonymous: (s) => s.openMode && !s.token && Boolean(s.user),
    isOwner: (s) => s.user?.role === 'owner',
    isGuest: (s) => s.user?.role === 'guest',
    /** owner or member — may create/edit/delete. Guests are read-only. */
    canWrite: (s) => s.user?.role === 'owner' || s.user?.role === 'member',
    username: (s) => s.user?.username ?? '',
  },

  actions: {
    async login(username: string, password: string, totp?: string) {
      const body: { username: string; password: string; totp?: string } = { username, password }
      if (totp) body.totp = totp
      const data = await postJson<LoginResponse>('/login', body)
      this.token = data.token
      this.expiresAt = data.expires_at
      this.hardExpiry = data.hard_expiry
      this.renewedAt = Date.now()
      this.maxSessionMs = Math.max(0, Date.parse(data.hard_expiry) - this.renewedAt) || 0
      this.sessionEnded = false
      this.user = data.user
      this.enrollmentRequired = Boolean(data.totp_enrollment_required)
      this.passwordChangeRequired = Boolean(data.password_change_required)
      this.recoveryCodeUsed = Boolean(data.recovery_code_used)
      this.openMode = false // a real session supersedes any anonymous open-mode state
    },

    clearEnrollment() {
      this.enrollmentRequired = false
    },

    /** Raise the password-change screen: called by the API client on a 403
     *  auth.password_change_required. */
    requirePasswordChange() {
      this.passwordChangeRequired = true
    },

    clearPasswordChange() {
      this.passwordChangeRequired = false
    },

    dismissRecoveryNotice() {
      this.recoveryCodeUsed = false
    },

    /** Track the recovery-code counter after an enrolment or a regeneration. */
    setRecoveryCodesRemaining(n: number) {
      if (!this.user) return
      this.user.recovery_codes_remaining = n
      // A set just made is never an older one.
      this.user.recovery_codes_older = false
    },

    /** Raise the enrolment interstitial. Called by the API client when any
     *  route returns 403 auth.enrollment_required — e.g. an owner flipped the
     *  global TOTP policy to "required" while this session was live. */
    requireEnrollment() {
      this.enrollmentRequired = true
    },

    setEnrolled(v: boolean) {
      if (!this.user) return
      this.user.totp_enrolled = v
      if (!v) {
        this.user.recovery_codes_remaining = undefined
        this.user.recovery_codes_older = undefined
      }
    },

    async refresh() {
      if (!this.token) return
      const data = await postJson<RefreshResponse>('/refresh', {}, this.token)
      this.expiresAt = data.expires_at
      this.hardExpiry = data.hard_expiry
      this.renewedAt = Date.now()
    },

    async logout() {
      if (this.token) {
        // Best-effort: a network failure on logout still clears
        // local state so the SPA never deadlocks an unrecoverable
        // session.
        await postJson<unknown>('/logout', {}, this.token).catch(() => {})
      }
      this.clear()
    },

    /** A request found the session over: clears it, and the login page
     *  says so. clear() leaves the mark, for the other requests it refused. */
    endSession() {
      this.clear()
      this.sessionEnded = true
    },

    clear() {
      this.token = ''
      this.expiresAt = ''
      this.hardExpiry = ''
      this.renewedAt = 0
      this.maxSessionMs = 0
      this.user = null
      this.enrollmentRequired = false
      this.passwordChangeRequired = false
      this.recoveryCodeUsed = false
      this.openMode = false
    },

    /** Establish a token-less, read-only guest session for servers running
     *  GOSIDIAN_OPEN_MODE=readonly. Called at boot from /version. The guest
     *  role makes canWrite false and the RBAC limits reads to public projects;
     *  the server independently injects the same guest principal (BUG-018). */
    setAnonymous() {
      this.token = ''
      this.expiresAt = ''
      this.hardExpiry = ''
      this.renewedAt = 0
      this.maxSessionMs = 0
      this.user = { id: 'anonymous', username: 'guest', role: 'guest' }
      this.enrollmentRequired = false
      this.passwordChangeRequired = false
      this.recoveryCodeUsed = false
      this.openMode = true
    },
  },

  persist: {
    key: 'gosidian.auth',
    storage: localStorage,
    paths: [
      'token',
      'expiresAt',
      'hardExpiry',
      'renewedAt',
      'maxSessionMs',
      'sessionEnded',
      'user',
      'enrollmentRequired',
      'passwordChangeRequired',
      'recoveryCodeUsed',
    ],
  },
})
