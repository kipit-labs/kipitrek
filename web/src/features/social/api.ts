import type { Person } from '@/features/account/displayName'
import type { Hike, Tracks } from '@/features/hikes/api'
import { api } from '@/lib/api'

/** A user card: what kipitrek adds to the shared profile. */
export type PublicUser = Person & { createdAt: string }

/** Since when they hike here, which the shared profile lacks. */
export function getUserCard(id: string) {
  return api<PublicUser>(`/users/${id}`)
}

export function listUserHikes(id: string) {
  return api<Hike[]>(`/users/${id}/hikes`)
}

export function getUserTracks(id: string) {
  return api<Tracks>(`/users/${id}/hikes/tracks`)
}
