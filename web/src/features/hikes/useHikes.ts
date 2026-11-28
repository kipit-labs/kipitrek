import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import { hikeSummits, listSummits } from '@/features/stats/summits'

import { deleteHikes, exportHikes, getTiles, getTracks, listHikes, listLabels, markHikeDone, updateHike, uploadHikes } from './api'

const keys = {
  all: ['hikes'] as const,
  list: ['hikes', 'list'] as const,
  tracks: ['hikes', 'tracks'] as const,
  labels: ['hikes', 'labels'] as const,
  tiles: ['hikes', 'tiles'] as const,
  summits: ['hikes', 'summits'] as const,
}

export function useHikes() {
  return useQuery({ queryKey: keys.list, queryFn: listHikes })
}

export function useTracks() {
  return useQuery({ queryKey: keys.tracks, queryFn: getTracks })
}

/** The signed-in user's explored tiles by hike; fetched only when `enabled`. */
export function useTiles(enabled = true) {
  return useQuery({ queryKey: keys.tiles, queryFn: getTiles, enabled })
}

/** Every peak the signed-in user reached, with the hikes that went over it. */
export function useSummits() {
  return useQuery({ queryKey: keys.summits, queryFn: listSummits })
}

/** The peaks one hike went over. */
export function useHikeSummits(id: string) {
  return useQuery({ queryKey: ['hikes', 'summits', id], queryFn: () => hikeSummits(id), staleTime: Infinity })
}

export function useLabels() {
  return useQuery({ queryKey: keys.labels, queryFn: listLabels })
}

export function useUploadHikes() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: uploadHikes,
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.all }),
  })
}

export function useUpdateHike() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: updateHike,
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.all }),
  })
}

export function useMarkHikeDone() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: markHikeDone,
    // Not awaited: the refetched hike is no longer planned, which unmounts the dialog before the callbacks given to
    // mutate (toast, closing) could run.
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.all })
    },
  })
}

export function useDeleteHikes() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: deleteHikes,
    // Not awaited: refetching the deleted hike's page answers 404 and unmounts the dialog before the callbacks given
    // to mutate (toast, leaving the page) could run.
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.all })
    },
  })
}

export function useExportHikes() {
  return useMutation({ mutationFn: exportHikes })
}
