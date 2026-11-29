import { useQuery } from '@tanstack/react-query'

import { getUserCard, getUserTracks, listUserHikes } from './api'

// Under the shared package's 'social' prefix, which a friendship change refetches: it can show or hide them.
const keys = {
  card: (id: string) => ['social', 'card', id] as const,
  hikes: (id: string) => ['social', 'hikes', id] as const,
  tracks: (id: string) => ['social', 'tracks', id] as const,
}

export function useUserCard(id: string) {
  return useQuery({ queryKey: keys.card(id), queryFn: () => getUserCard(id) })
}

export function useUserHikes(id: string, enabled: boolean) {
  return useQuery({ queryKey: keys.hikes(id), queryFn: () => listUserHikes(id), enabled })
}

export function useUserTracks(id: string, enabled: boolean) {
  return useQuery({ queryKey: keys.tracks(id), queryFn: () => getUserTracks(id), enabled })
}
