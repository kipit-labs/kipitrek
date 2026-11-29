import type { Person } from '@/features/account/displayName'
import type { Visibility } from '@/features/auth/api'
import type { Hike, Tracks } from '@/features/hikes/api'
import { api } from '@/lib/api'

/** A user card: what kipitrek adds to the shared profile. */
export type PublicUser = Person & { createdAt: string }

/** How the viewer relates to a user. */
export type Relation = 'none' | 'self' | 'friends' | 'outgoing' | 'incoming'

export type UserProfile = {
  user: Person
  visibility: Visibility
  relation: Relation
  /** False when the user's hikes are hidden from the viewer. */
  canView: boolean
}

export type Connections = {
  friends: Person[]
  incoming: Person[]
  outgoing: Person[]
}

export function getUserProfile(id: string) {
  return api<UserProfile>(`/social/people/${id}`)
}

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

export function getConnections() {
  return api<Connections>('/social/connections')
}

/** Sends a friend request, or accepts the one this user sent. */
export async function addFriend(id: string) {
  const res = await api<{ relation: Relation }>(`/social/friends/${id}`, { method: 'PUT' })
  return res.relation
}

/** Unfriends, cancels a sent request or declines a received one. */
export function removeFriend(id: string) {
  return api<void>(`/social/friends/${id}`, { method: 'DELETE' })
}
