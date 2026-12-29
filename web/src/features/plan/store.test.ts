import { beforeEach, expect, test } from 'vitest'

import { usePlan } from './store'

const point = { lon: 6, lat: 45, straight: false }
const ids = () => usePlan.getState().history.at(-1)!.map((p) => p.id)

beforeEach(() => usePlan.getState().reset())

test('a point never takes the id of one an undo brings back', () => {
  const { add, change, undo } = usePlan.getState()
  add(point)
  add(point)
  change((ps) => ps.slice(0, 1))
  add(point)
  expect(ids()).toEqual([1, 3])
  undo()
  undo()
  expect(ids()).toEqual([1, 2])
})

test('clearing is undone, and undoing stops at the start', () => {
  const { add, change, undo } = usePlan.getState()
  add(point)
  change(() => [])
  expect(ids()).toEqual([])
  undo()
  expect(ids()).toEqual([1])
  undo()
  undo()
  expect(usePlan.getState().history).toEqual([[]])
})

test('the browser keeps the last steps only', () => {
  for (let i = 0; i < 30; i++) usePlan.getState().add(point)
  const kept = usePlan.persist.getOptions().partialize!(usePlan.getState()) as { history: unknown[][] }
  expect(kept.history).toHaveLength(21)
  expect(kept.history.at(-1)).toHaveLength(30)
})
