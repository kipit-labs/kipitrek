// Makes a GPX file of a walk along one of the demo's routes, as a watch would have recorded it.
import { chance } from './chance'
import { routes } from './routes'

export type RouteId = keyof typeof routes
type Point = { lat: number; lon: number; ele: number; at: number }

const STEP = 35 // seconds between two points

/** The route's points, each at metres from the start. */
export function decode(id: RouteId): Point[] {
  const text = routes[id]
  const points: Point[] = []
  let i = 0
  const next = () => {
    let value = 0
    let shift = 0
    let part
    do {
      part = text.charCodeAt(i++) - 63
      value |= (part & 31) << shift
      shift += 5
    } while (part >= 32)
    return value & 1 ? ~(value >> 1) : value >> 1
  }
  let [lat, lon, ele, at] = [0, 0, 0, 0]
  while (i < text.length) {
    const [dLat, dLon, dEle] = [next(), next(), next()]
    if (points.length) at += Math.hypot(dLat * 1.106, dLon * 1.113 * Math.cos((lat * Math.PI) / 18e6))
    ;[lat, lon, ele] = [lat + dLat, lon + dLon, ele + dEle]
    points.push({ lat: lat / 1e5, lon: lon / 1e5, ele, at })
  }
  return points
}

/**
 * The route walked from start, slower uphill and with a break at the top. fitness is the pace, about 1; without a start,
 * only where it goes.
 */
export function gpx(id: RouteId, name: string, start?: number, fitness = 1): string {
  const way = decode(id)
  const top = way.reduce((a, b) => (b.ele > a.ele ? b : a))
  const seed = start ? start / 86_400_000 : 0
  const out: string[] = []
  const add = (p: Omit<Point, 'at'>, time: number, heart: number, steps: number) => {
    // A watch is a few metres off, never by the same.
    const off = (n: number) => start ? (chance(seed + time + n) - 0.5) * 4e-5 : 0
    const sensors = start && `<time>${new Date(start + time * 1000).toISOString().slice(0, 19)}Z</time><extensions><gpxtpx:TrackPointExtension><gpxtpx:hr>${Math.round(heart)}</gpxtpx:hr><gpxtpx:cad>${Math.round(steps)}</gpxtpx:cad></gpxtpx:TrackPointExtension></extensions>`
    out.push(`<trkpt lat="${(p.lat + off(1)).toFixed(6)}" lon="${(p.lon + off(2)).toFixed(6)}"><ele>${p.ele.toFixed(1)}</ele>${sensors ?? ''}</trkpt>`)
  }
  let [time, at, i, heart] = [0, 0, 1, 88]
  let rest = 1200 + 1500 * chance(seed)
  while (i < way.length) {
    const [a, b] = [way[i - 1], way[i]]
    const slope = b.at > a.at ? (b.ele - a.ele) / (b.at - a.at) : 0
    const part = b.at > a.at ? (at - a.at) / (b.at - a.at) : 0
    const steady = 0.92 + 0.16 * chance(seed + Math.floor(time / 300))
    const pace = 1.45 * fitness * steady * Math.exp(-3 * Math.abs(slope + 0.05)) // Tobler's hiking function, metres a second
    heart += (102 + 210 * Math.min(0.26, Math.max(slope, 0)) + 9 * chance(seed + time) - heart) * 0.22
    const here = { lat: a.lat + (b.lat - a.lat) * part, lon: a.lon + (b.lon - a.lon) * part, ele: a.ele + (b.ele - a.ele) * part }
    add(here, time, heart, 50 + 6 * chance(seed + time + 0.3) - 14 * Math.min(0.5, Math.abs(slope)))
    if (rest && at >= top.at - 5) {
      for (; rest > 0; rest -= 120) add(here, (time += 120), (heart += (84 - heart) * 0.3), 0)
      rest = 0
    }
    time += STEP
    at += pace * STEP
    while (i < way.length && way[i].at <= at) i++
  }
  add(way[way.length - 1], time, heart, 40)
  return `<?xml version="1.0" encoding="UTF-8"?><gpx version="1.1" creator="kipitrek demo" xmlns="http://www.topografix.com/GPX/1/1" xmlns:gpxtpx="http://www.garmin.com/xmlschemas/TrackPointExtension/v1"><trk><name>${name}</name><trkseg>${out.join('')}</trkseg></trk></gpx>`
}
