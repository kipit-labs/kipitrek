import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from 'recharts'

import { ChartContainer, ChartLegend, ChartLegendContent, ChartTooltip, ChartTooltipContent } from '@kipit-labs/kipitidy/chart'
import { Segmented, SegmentedItem } from '@kipit-labs/kipitidy/segmented'
import { paceFrom, toblerMS, type PaceBucket } from '@/features/hikes/estimate'
import { useWalked } from '@/features/hikes/useEstimate'
import { formatNumber } from '@/lib/format'

/** Under this much ground at a gradient, your speed there is mostly a guess: it is left out. */
const MIN_GROUND_M = 300
/** From this gradient up, in percent, it is climbing. */
const CLIMB = 10

/** The slopes named under the chart, where it goes. */
const TICKS = [-40, -30, -20, -10, 0, 10, 20, 30, 40]

type Unit = 'speed' | 'climb'

// Meters up or down an hour at a gradient: the distance is measured flat.
const verticalMH = (ms: number, gradient: number) => (ms * 3600 * Math.abs(gradient)) / 100

const percent = (g: number) => `${g > 0 ? '+' : ''}${formatNumber(g)} %`

/** How fast you walk uphill and downhill, over all your timed hikes, next to an average hiker. */
export function PaceCard() {
  const { t } = useTranslation()
  const walked = useWalked().data
  const [unit, setUnit] = useState<Unit>('speed')
  const format = (v: number) => (unit === 'speed' ? `${formatNumber(v, { maximumFractionDigits: 1 })} km/h` : `${formatNumber(Math.round(v))} m/h`)
  const rows = useMemo(() => paceRows(walked ?? [], unit), [walked, unit])
  const ticks = TICKS.filter((g) => g >= rows[0]?.gradient && g <= rows[rows.length - 1].gradient)
  const climb = useMemo(() => climbing(walked ?? []), [walked])
  if (!walked) return null

  return (
    <section className="bg-card space-y-3 rounded-xl border p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-medium">{t('pace.title')}</h2>
        {rows.length > 0 && (
          <Segmented size="sm" value={unit} onValueChange={(v) => setUnit(v as Unit)} aria-label={t('stats.metric')}>
            <SegmentedItem value="speed">{t('pace.speed')}</SegmentedItem>
            <SegmentedItem value="climb">{t('pace.vertical')}</SegmentedItem>
          </Segmented>
        )}
      </div>
      {rows.length === 0 ? (
        <p className="text-muted-foreground py-8 text-center text-sm">{t('pace.empty')}</p>
      ) : (
        <>
          {climb && (
            <p className="text-muted-foreground text-sm">
              {t('pace.climbing', { rate: formatNumber(Math.round(climb.rate / 10) * 10), gradient: percent(climb.gradient) })}
            </p>
          )}
          <ChartContainer
            config={{
              you: { label: t('pace.you'), color: 'var(--chart-speed)' },
              average: { label: t('pace.average'), color: 'var(--muted-foreground)' },
            }}
            className="aspect-auto h-64 w-full"
          >
            <LineChart data={rows} margin={{ top: 8, right: 12, bottom: 0, left: 0 }}>
              <CartesianGrid vertical={false} strokeDasharray="3 3" />
              <XAxis dataKey="gradient" type="number" domain={['dataMin', 'dataMax']} ticks={ticks} tickLine={false} axisLine={false} tickFormatter={percent} />
              <YAxis width={64} tickLine={false} axisLine={false} tickCount={4} tickFormatter={format} />
              <ChartTooltip
                content={
                  <ChartTooltipContent
                    indicator="line"
                    labelFormatter={(_, p) => t('pace.at', { gradient: percent(Number(p[0]?.payload.gradient)) })}
                    valueFormatter={format}
                  />
                }
              />
              <ChartLegend content={<ChartLegendContent />} />
              <Line dataKey="average" stroke="var(--color-average)" strokeWidth={1.5} strokeDasharray="4 4" dot={false} isAnimationActive={false} />
              <Line dataKey="you" stroke="var(--color-you)" strokeWidth={2} dot={{ r: 3 }} isAnimationActive={false} />
            </LineChart>
          </ChartContainer>
          <details className="text-sm">
            <summary className="text-muted-foreground hover:text-foreground cursor-pointer select-none">{t('stats.showTable')}</summary>
            <table className="mt-2 w-full tabular-nums">
              <thead className="text-muted-foreground text-xs">
                <tr className="border-b text-right [&>th]:py-1.5 [&>th]:font-medium">
                  <th className="text-left">{t('pace.gradient')}</th>
                  <th>{t('pace.you')}</th>
                  <th>{t('pace.average')}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.gradient} className="border-b text-right last:border-0 [&>td]:py-1.5">
                    <td className="text-left">{percent(r.gradient)}</td>
                    <td>{format(r.you)}</td>
                    <td>{format(r.average)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </details>
        </>
      )}
    </section>
  )
}

/** The curve over the gradients you walked enough of; none before your pace is known. */
function paceRows(walked: PaceBucket[], unit: Unit) {
  const pace = paceFrom(walked)
  if (!pace.personal) return []
  const value = (ms: number, g: number) => (unit === 'speed' ? ms * 3.6 : verticalMH(ms, g))
  return walked
    .filter((b) => b.distanceM >= MIN_GROUND_M)
    .map(({ gradient: g }) => ({ gradient: g, you: value(pace.speedMS(g), g), average: value(toblerMS(g), g) }))
}

/** How fast you climb on the slope you climb the longest. */
function climbing(walked: PaceBucket[]) {
  const up = walked.filter((b) => b.gradient >= CLIMB && b.distanceM >= MIN_GROUND_M)
  if (up.length === 0) return null
  const { gradient } = up.reduce((a, b) => (b.movingS > a.movingS ? b : a))
  return { gradient, rate: verticalMH(paceFrom(walked).speedMS(gradient), gradient) }
}
