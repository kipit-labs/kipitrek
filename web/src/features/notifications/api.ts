import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import type { Person } from '@/features/account/displayName'
import { api } from '@/lib/api'

/** What others did about one hike or friendship: actor did it last, one of `actors` people. */
export type Notification = {
  id: string
  type: 'kudos' | 'comment' | 'tagged' | 'friend_request' | 'friend_accepted'
  actor: Person
  actors: number
  hike?: { id: string; name: string }
  at: string
  read: boolean
}

type NotificationsPage = { notifications: Notification[]; next: string | null }

const keys = {
  all: ['notifications'] as const,
  list: ['notifications', 'list'] as const,
  unread: ['notifications', 'unread'] as const,
}

/** How many notifications are unread, asked again every minute and when the app comes back to the front. */
export function useUnreadCount() {
  return useQuery({
    queryKey: keys.unread,
    queryFn: () => api<{ count: number }>('/notifications/unread-count'),
    select: (r) => r.count,
    refetchInterval: 60_000,
    refetchOnWindowFocus: 'always',
  })
}

export function useNotifications() {
  return useInfiniteQuery({
    queryKey: keys.list,
    queryFn: ({ pageParam }) =>
      api<NotificationsPage>(pageParam ? `/notifications?cursor=${encodeURIComponent(pageParam)}` : '/notifications'),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next,
  })
}

/** Marks one notification read, or all without an id, as they were at `until`. */
export function useMarkRead() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { id?: string; until: string }) =>
      api<void>('/notifications/read', { method: 'POST', body: JSON.stringify(body) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.all }),
  })
}
