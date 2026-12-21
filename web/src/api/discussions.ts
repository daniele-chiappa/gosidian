import client from './client'

/** One message of a discussion (IMP-265). */
export interface DiscussionMessage {
  id: string
  at: string
  author: string
  person?: boolean
  system?: boolean
  by?: string
  level: number
  to?: string[]
  re?: string
  priority?: 'low' | 'high'
  text: string
}

/** Who writes: a role of the team or a person, at the level the team gives. */
export interface DiscussionAuthor {
  name: string
  person?: boolean
  level: number
}

/** A discussion as read: its roster, status and the messages after a cursor. */
export interface DiscussionPage {
  path: string
  team: string
  folder: string
  topic?: string
  status: 'open' | 'paused' | 'closed'
  chair: string
  roles: Record<string, number>
  approvers?: string[]
  /** The accounts at level 100 the discussion names, and those that wrote in it lately. */
  moderators?: string[]
  people?: string[]
  /** The accounts that read the project: a message may mention them too, and tells them. */
  members?: string[]
  wake: string
  resident?: string[]
  /** When each resident role last waited on the discussion. */
  listening?: Record<string, string>
  messages: DiscussionMessage[]
  next?: string
  more?: boolean
  you?: DiscussionAuthor
  /** Each message's Markdown as HTML, by its id, as the server renders a note's: sanitize it before showing it. */
  html?: Record<string, string>
}

export async function fetchDiscussion(
  path: string,
  since?: string,
  limit?: number,
): Promise<DiscussionPage> {
  const params: Record<string, string | number> = { path }
  if (since) params.since = since
  if (limit) params.limit = limit
  const { data } = await client.get<DiscussionPage>('/discussions', { params })
  return data
}

/** What a message woke: the roles whose agents it started, those it did not and why, the limit that paused it. */
export interface DiscussionWake {
  woke?: string[]
  held?: Record<string, string>
  paused?: string
  /** The people the message mentions whom the project's pipelines tell on the phone. */
  told?: string[]
  /** What the message's command did: the task it created, or why it failed. */
  command?: { kind: string; task?: string; error?: string }
}

export async function postDiscussion(
  path: string,
  text: string,
  opts: { replyTo?: string; priority?: string } = {},
): Promise<{ message: DiscussionMessage; wake?: DiscussionWake; html?: Record<string, string> }> {
  const { data } = await client.post<{
    message: DiscussionMessage
    wake?: DiscussionWake
    html?: Record<string, string>
  }>('/discussions', {
    path,
    text,
    reply_to: opts.replyTo ?? '',
    priority: opts.priority ?? '',
  })
  return data
}

/** Says the discussion is open in sight: a mention does not tell the person on the phone for a while. */
export async function markDiscussionSeen(path: string): Promise<void> {
  await client.post('/discussions', { path, seen: true })
}

export async function setDiscussionStatus(
  path: string,
  status: DiscussionPage['status'],
): Promise<void> {
  await client.post('/discussions', { path, status })
}
