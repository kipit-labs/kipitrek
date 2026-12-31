// The other servers kipitrek asks, answered here: nothing the demo's server does leaves the browser. OpenStreetMap's list
// of peaks is a short one, and the weather is made up.
import { chance } from './chance'
import { peaks } from './peaks'

/** Takes the place of the worker's fetch, which is the server's from then on. */
export function answerServices() {
  self.fetch = async (input) => {
    const url = new URL(input instanceof Request ? input.url : input)
    if (url.hostname === 'overpass-api.de') return Response.json({ elements: peaks.map(([id, name, ele, lat, lon]) => ({ id, lat, lon, tags: { name, ele: String(ele) } })) })
    if (url.hostname === 'archive-api.open-meteo.com') return Response.json(weather(url.searchParams))
    throw new TypeError('not in the demo')
  }
}

/** Open-Meteo's answer for the places and days of params: each day's own sky, colder in winter, at night and higher up. */
function weather(params: URLSearchParams) {
  const list = (name: string) => params.get(name)!.split(',')
  const elevations = list('elevation').map(Number)
  const from = Date.parse(params.get('start_date')!)
  const hours = (Date.parse(params.get('end_date')!) - from) / 3_600_000 + 24
  return elevations.map((elevation) => {
    const hourly: Record<string, (string | number)[]> = {}
    const add = (values: Record<string, string | number>) => Object.entries(values).forEach(([name, value]) => (hourly[name] ??= []).push(value))
    for (let i = 0; i < hours; i++) {
      const at = new Date(from + i * 3_600_000)
      const day = Math.floor(at.getTime() / 86_400_000)
      const hour = at.getUTCHours()
      const season = Math.cos(((day % 365.25) - 200) * ((2 * Math.PI) / 365.25)) // 1 in July, -1 in January
      const sky = chance(day)
      const temp = 14 + 9 * season + 7 * (chance(day + 0.5) - 0.5) - elevation * 0.0062 + 4 * Math.cos((hour - 14) * (Math.PI / 12))
      const wet = sky > 0.86 && hour >= 12
      const wind = 6 + 16 * chance(day + 0.25) + elevation / 250
      const cloud = Math.min(100, Math.round((sky > 0.86 ? 70 : sky * 75) + 12 * chance(day + hour / 24)))
      add({
        time: at.toISOString().slice(0, 16),
        temperature_2m: round(temp),
        apparent_temperature: round(temp - wind / 9),
        precipitation: wet ? round(0.3 + chance(day + hour)) : 0,
        snowfall: wet && temp < 0 ? round(0.4 + chance(day + hour)) : 0,
        wind_speed_10m: round(wind),
        wind_gusts_10m: round(wind * 1.7),
        cloud_cover: cloud,
        weather_code: wet ? (temp < 0 ? 71 : 61) : cloud > 75 ? 3 : cloud > 40 ? 2 : cloud > 20 ? 1 : 0,
      })
    }
    return { hourly }
  })
}

const round = (n: number) => Math.round(n * 10) / 10
