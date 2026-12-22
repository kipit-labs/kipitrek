// A fake BRouter for the UI tests: the way between two points bends off the straight line and climbs 100 m, and south
// of 44° N there is none.
import { createServer } from 'node:http'

createServer((req, res) => {
  const url = new URL(req.url, 'http://localhost')
  if (url.pathname !== '/brouter') return res.writeHead(404).end()
  const [[lon1, lat1], [lon2, lat2]] = url.searchParams.get('lonlats').split('|').map((p) => p.split(',').map(Number))
  if (Math.min(lat1, lat2) < 44) return res.writeHead(400).end('to-position not mapped in existing datafile\n')
  const coordinates = Array.from({ length: 41 }, (_, i) => {
    const t = i / 40
    const bend = Math.sin(t * Math.PI) * 0.15
    return [lon1 + (lon2 - lon1) * t + (lat2 - lat1) * bend, lat1 + (lat2 - lat1) * t - (lon2 - lon1) * bend, 1000 + 100 * t]
  })
  res.writeHead(200, { 'content-type': 'application/vnd.geo+json' })
  res.end(JSON.stringify({ type: 'FeatureCollection', features: [{ type: 'Feature', properties: {}, geometry: { type: 'LineString', coordinates } }] }))
}).listen(Number(process.argv[2]))
