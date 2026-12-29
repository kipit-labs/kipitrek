import { Plus, Save, Trash2, Undo2 } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

import { Button } from '@kipit-labs/kipitidy/button'
import { FloatingInput } from '@kipit-labs/kipitidy/floating-input'
import { Segmented, SegmentedItem } from '@kipit-labs/kipitidy/segmented'
import { SidebarTrigger } from '@kipit-labs/kipitidy/sidebar'
import { MapControls, MapMarker, MapRoute, MarkerContent, useMap } from '@/components/ui/map'
import { MAX_NAME_LENGTH } from '@/features/hikes/api'
import { unionBounds } from '@/features/hikes/bounds'
import { useEstimate } from '@/features/hikes/useEstimate'
import { useHikes, useUploadHikes } from '@/features/hikes/useHikes'
import { LayeredMap } from '@/features/map/LayeredMap'
import { NotificationBell } from '@/features/notifications/NotificationBell'
import { ElevationLine } from '@/features/record/ElevationLine'
import { ROUTE_COLOR } from '@/features/record/route'
import { distanceM, toGpx } from '@/features/record/track'
import { codeMessage, errorMessage } from '@/lib/errors'
import { formatDistance, formatDuration, formatElevation } from '@/lib/format'

import { joinLegs, type Leg } from './route'
import { usePlan } from './store'
import { useLegs } from './useLegs'

/** Draws a route on the map, along paths or straight, and saves it as a planned hike. */
export function PlanPage() {
  const { t } = useTranslation()
  const { history, change, add, undo } = usePlan()
  const [straight, setStraight] = useState(false)
  const waypoints = history[history.length - 1]
  const legs = useLegs(waypoints)
  const hikes = useHikes()

  return (
    <>
      <div className="absolute top-2 left-2 z-10 flex items-center gap-1.5">
        <SidebarTrigger className="bg-background shadow-sm" variant="outline" />
        <NotificationBell className="bg-background shadow-sm" variant="outline" />
      </div>
      <h1 className="sr-only">{t('plan.title')}</h1>
      {/* Opens on the route being drawn, else where you hike, so once that is known. */}
      {!hikes.isPending && (
        <LayeredMap
          center={[2.35, 46.6]}
          zoom={5}
          bounds={
            unionBounds(waypoints.map((p) => [p.lon, p.lat, p.lon, p.lat])) ?? unionBounds((hikes.data ?? []).map((h) => h.bounds)) ?? undefined
          }
          fitBoundsOptions={{ padding: 64, maxZoom: 15 }}
          className="size-full"
        >
          <MapControls position="top-right" className="top-12" showZoom showLocate />
          <AddPoints onAdd={(lon, lat) => add({ lon, lat, straight })} />
          {legs.map(({ leg, rough }, i) => (
            <MapRoute
              key={waypoints[i + 1].id}
              id={`leg-${waypoints[i + 1].id}`}
              coordinates={leg.points.map(([lon, lat]): [number, number] => [lon, lat])}
              color={ROUTE_COLOR}
              width={rough ? 2 : 5}
              opacity={rough ? 0.5 : 0.9}
              dashArray={rough || waypoints[i + 1].straight ? [2, 1.5] : undefined}
              interactive={false}
            />
          ))}
          {waypoints.map((p, i) => (
            <MapMarker
              key={p.id}
              longitude={p.lon}
              latitude={p.lat}
              draggable
              onClick={(e) => {
                e.stopPropagation() // else the map hears it too, and adds a point here
                change((ps) => ps.filter((q) => q.id !== p.id))
              }}
              onDragEnd={({ lng, lat }) => change((ps) => ps.map((q) => (q.id === p.id ? { ...q, lon: lng, lat } : q)))}
            >
              <MarkerContent>
                <button
                  type="button"
                  aria-label={t('plan.remove', { number: i + 1 })}
                  title={t('plan.removeHint')}
                  className="focus-visible:ring-ring flex size-7 items-center justify-center rounded-full border-2 border-white text-xs font-semibold text-white shadow-md outline-none focus-visible:ring-3"
                  style={{ backgroundColor: ROUTE_COLOR }}
                >
                  {i + 1}
                </button>
              </MarkerContent>
            </MapMarker>
          ))}
        </LayeredMap>
      )}
      <div className="bg-background/95 absolute inset-x-2 bottom-2 z-10 space-y-3 rounded-xl border p-3 shadow-lg backdrop-blur sm:right-auto sm:w-96">
        <div className="flex items-center justify-between gap-2">
          <Segmented size="sm" value={straight ? 'straight' : 'paths'} onValueChange={(v) => setStraight(v === 'straight')} aria-label={t('plan.mode')}>
            <SegmentedItem value="paths">{t('plan.paths')}</SegmentedItem>
            <SegmentedItem value="straight">{t('plan.straight')}</SegmentedItem>
          </Segmented>
          <div className="flex gap-2">
            <Button variant="outline" size="icon-sm" disabled={waypoints.length === 0} aria-label={t('plan.clear')} title={t('plan.clear')} onClick={() => change(() => [])}>
              <Trash2 />
            </Button>
            <Button variant="outline" size="sm" disabled={history.length === 1} onClick={undo}>
              <Undo2 />
              {t('plan.undo')}
            </Button>
          </div>
        </div>
        {waypoints.length < 2 ? (
          <p className="text-muted-foreground py-2 text-center text-sm">{t(waypoints.length === 0 ? 'plan.start' : 'plan.next')}</p>
        ) : (
          <Summary legs={legs} />
        )}
      </div>
    </>
  )
}

/** Adds a point where the map is clicked; from a keyboard, at its centre. */
function AddPoints({ onAdd }: { onAdd: (lon: number, lat: number) => void }) {
  const { t } = useTranslation()
  const { map } = useMap()
  const latest = useRef(onAdd)
  useEffect(() => {
    latest.current = onAdd
  })
  useEffect(() => {
    if (!map) return
    const click = (e: { lngLat: { lng: number; lat: number } }) => latest.current(e.lngLat.lng, e.lngLat.lat)
    const canvas = map.getCanvas()
    canvas.style.cursor = 'crosshair'
    map.on('click', click)
    return () => {
      map.off('click', click)
      canvas.style.cursor = ''
    }
  }, [map])
  return (
    <Button
      variant="outline"
      size="sm"
      className="bg-background sr-only top-2 left-1/2 z-10 -translate-x-1/2 focus-visible:not-sr-only focus-visible:absolute"
      onClick={() => {
        const c = map?.getCenter()
        if (c) onAdd(c.lng, c.lat)
      }}
    >
      <Plus />
      {t('plan.addCentre')}
    </Button>
  )
}

function Summary({ legs }: { legs: ReturnType<typeof useLegs> }) {
  const { t } = useTranslation()
  const estimate = useEstimate()
  const route = joinLegs(legs.map((l) => l.leg))
  const failed = legs.find((l) => l.error)
  const loading = legs.some((l) => l.loading)

  return (
    <>
      <dl className="grid grid-cols-3 text-center" aria-busy={loading}>
        <Stat label={t('hike.distance')} value={formatDistance(route.distanceM)} />
        <Stat label={t('hikes.columns.gain')} value={formatElevation(route.elevationGainM)} />
        <Stat label={t('hike.estTime')} value={`~${formatDuration(estimate.durationS(route))}`} title={estimate.note} />
      </dl>
      <Elevation points={route.points} />
      {failed && (
        <div role="alert" className="flex items-center justify-between gap-2 text-sm">
          <p className="text-destructive">{errorMessage(failed.error, t('plan.failed'))}</p>
          <Button variant="outline" size="sm" className="shrink-0" onClick={failed.retry}>
            {t('plan.retry')}
          </Button>
        </div>
      )}
      <SaveForm route={route} disabled={loading || !!failed} />
    </>
  )
}

function Stat({ label, value, title }: { label: string; value: string; title?: string }) {
  return (
    <div title={title}>
      <dt className="text-muted-foreground text-xs">{label}</dt>
      <dd className="font-semibold tabular-nums">{value}</dd>
    </div>
  )
}

function Elevation({ points }: { points: Leg['points'] }) {
  const profile = useMemo(() => {
    let along = 0
    const dist = points.map(([lon, lat], i) => {
      if (i > 0) along += distanceM({ lon: points[i - 1][0], lat: points[i - 1][1] }, { lon, lat })
      return along
    })
    return { dist, ele: points.map((p) => p[2]) }
  }, [points])
  if (profile.ele.every((e) => e === null)) return null
  return <ElevationLine {...profile} />
}

function SaveForm({ route, disabled }: { route: Leg; disabled: boolean }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const upload = useUploadHikes()
  const [name, setName] = useState('')

  function save(e: FormEvent) {
    e.preventDefault()
    const gpx = toGpx([route.points.map(([lon, lat, ele]) => ({ lon, lat, ele }))], name.trim() || t('plan.defaultName'))
    const failed = (message: string) => toast.error(message, { position: 'top-center' })
    upload.mutate(
      { files: [new File([gpx], 'route.gpx', { type: 'application/gpx+xml' })], planned: true, force: true }, // drawn on purpose, even if there is one like it
      {
        onSuccess: ([result]) => {
          if (result?.hike) {
            usePlan.getState().reset()
            navigate(`/hikes/${result.hike.id}`)
          } else failed(codeMessage(result?.code, result?.params, t('plan.saveFailed')))
        },
        onError: (err) => failed(errorMessage(err, t('plan.saveFailed'))),
      },
    )
  }

  return (
    <form onSubmit={save} className="flex items-center gap-2">
      <FloatingInput className="flex-1" size="sm" label={t('plan.name')} value={name} maxLength={MAX_NAME_LENGTH} onChange={(e) => setName(e.target.value)} />
      <Button type="submit" disabled={disabled || upload.isPending}>
        <Save />
        {t('plan.save')}
      </Button>
    </form>
  )
}
