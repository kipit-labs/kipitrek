import { useEffect, useLayoutEffect, useRef } from 'react'
import { useLocation, useNavigationType } from 'react-router'

/** What scrolls a page, marked data-page-scroll: the layout's height is fixed, so the window never does. */
const scroller = () => document.querySelector('[data-page-scroll]')

/**
 * Opens each page at its top, and where it was left on back and forward, as a browser does for pages the window
 * scrolls. A change of the query or the hash alone moves nothing. Call it once, over the routes.
 * shortcut: positions are in memory, keep them in sessionStorage if a reload has to find them.
 */
export function usePageScroll() {
  const { key, pathname } = useLocation()
  const type = useNavigationType()
  const tops = useRef(new Map<string, number>()) // by history entry
  const last = useRef({ key, pathname })
  const waiting = useRef(false) // for the page to be long enough: its position isn't one to keep

  useEffect(() => {
    const keep = (e: Event) => {
      if (!waiting.current && e.target === scroller()) tops.current.set(last.current.key, scroller()!.scrollTop)
    }
    document.addEventListener('scroll', keep, { capture: true, passive: true })
    return () => document.removeEventListener('scroll', keep, { capture: true })
  }, [])

  useLayoutEffect(() => {
    const before = last.current
    if (before.key === key) return
    last.current = { key, pathname }
    if (type !== 'POP') {
      if (before.pathname === pathname) tops.current.set(key, tops.current.get(before.key) ?? 0)
      else scroller()?.scrollTo({ top: 0, behavior: 'instant' })
      return
    }

    const top = tops.current.get(key) ?? 0
    const go = () => {
      const el = scroller()
      el?.scrollTo({ top, behavior: 'instant' })
      if (el && Math.abs(el.scrollTop - top) < 2) stop()
    }
    // Once the page is laid out, then as it loads, unless the person scrolls meanwhile.
    const frame = requestAnimationFrame(go)
    const loading = new MutationObserver(go)
    loading.observe(document.body, { childList: true, subtree: true })
    const inputs = ['wheel', 'touchstart', 'pointerdown', 'keydown']
    const stop = () => {
      waiting.current = false
      cancelAnimationFrame(frame)
      loading.disconnect()
      inputs.forEach((i) => window.removeEventListener(i, stop, { capture: true }))
    }
    waiting.current = true
    inputs.forEach((i) => window.addEventListener(i, stop, { capture: true, passive: true }))
    return stop
  }, [key, pathname, type])
}
