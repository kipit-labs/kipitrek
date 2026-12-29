import { create } from 'zustand'
import { persist } from 'zustand/middleware'

import { safeStorage } from '@/lib/storage'

import type { Waypoint } from './route'

/** How many steps can be undone after a reload: each holds the whole route. */
const KEPT_STEPS = 20

type PlanState = {
  /** The route's points after each change, the current ones last. */
  history: Waypoint[][]
  change: (to: (points: Waypoint[]) => Waypoint[]) => void
  add: (point: Omit<Waypoint, 'id'>) => void
  undo: () => void
  /** Forgets the route, for good. */
  reset: () => void
}

/** The route being drawn. Saved to the browser, so leaving the page or a reload loses nothing. */
export const usePlan = create<PlanState>()(
  persist(
    (set, get) => ({
      history: [[]],
      change: (to) => set(({ history }) => ({ history: [...history, to(history[history.length - 1])] })),
      add: (point) => {
        // Past every id an undo can bring back.
        const id = Math.max(0, ...get().history.flatMap((points) => points.map((p) => p.id))) + 1
        get().change((points) => [...points, { ...point, id }])
      },
      undo: () => set(({ history }) => (history.length > 1 ? { history: history.slice(0, -1) } : {})),
      reset: () => set({ history: [[]] }),
    }),
    { name: 'plan', storage: safeStorage, partialize: ({ history }) => ({ history: history.slice(-KEPT_STEPS - 1) }) },
  ),
)
