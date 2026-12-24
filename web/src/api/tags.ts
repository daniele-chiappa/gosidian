import client from './client'
import type { ListResp } from './listResp'

export interface TagCount {
  tag: string
  count: number
}

export interface NoteSummary {
  path: string
  title: string
}

export interface TagNotesResponse {
  items: NoteSummary[]
  total: number
}

export async function listTags(project?: string): Promise<TagCount[]> {
  const { data } = await client.get<ListResp<TagCount>>('/tags', {
    params: project ? { project } : undefined,
  })
  return data.items
}

export async function notesByTag(tag: string, project?: string): Promise<NoteSummary[]> {
  const { data } = await client.get<TagNotesResponse>(`/tags/${encodeURIComponent(tag)}`, {
    params: project ? { project } : undefined,
  })
  return data.items
}
