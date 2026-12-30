import { Search, SlidersHorizontal, X } from 'lucide-react'
import { useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@kipit-labs/kipitidy/button'
import { FloatingInput } from '@kipit-labs/kipitidy/floating-input'
import { Label } from '@kipit-labs/kipitidy/label'
import { PersonAvatar } from '@kipit-labs/kipitidy/person-avatar'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle, SheetTrigger } from '@kipit-labs/kipitidy/sheet'
import { usePicture } from '@kipit-labs/social'
import { displayName, type Person } from '@/features/account/displayName'
import { cn } from '@/lib/utils'

import type { Hike } from './api'
import { activeFilterCount, hikePeople, useHikeFilters } from './filters'

type Props = {
  /** All the user's hikes, to offer their labels and people as filters. */
  hikes: Hike[]
  userId: string | undefined
  /** How many hikes match the current filters. */
  matched: number
  className?: string
}

/** Search box plus a sheet of filters on the user's hikes. */
export function FilterBar({ hikes, userId, matched, className }: Props) {
  const { t } = useTranslation()
  const { filters, setFilters, clearFilters } = useHikeFilters()
  const active = activeFilterCount(filters)

  return (
    <div className={cn('flex items-center gap-1.5', className)}>
      <FloatingInput
        size="sm"
        type="search"
        label={t('filters.search')}
        icon={<Search />}
        value={filters.query}
        onChange={(e) => setFilters({ query: e.target.value })}
        className="w-40 sm:w-56"
        inputClassName="bg-background dark:bg-background"
      />
      <Sheet>
        <SheetTrigger asChild>
          <Button variant="outline" className="bg-background h-10 rounded-lg" aria-label={t('filters.title')}>
            <SlidersHorizontal />
            <span className="hidden sm:inline">{t('filters.title')}</span>
            {active > 0 && (
              <span className="bg-primary text-primary-foreground rounded-full px-1.5 text-xs tabular-nums">{active}</span>
            )}
          </Button>
        </SheetTrigger>
        <FilterSheet hikes={hikes} userId={userId} matched={matched} />
      </Sheet>
      {active > 0 && (
        <>
          <span className="bg-background/80 text-muted-foreground hidden rounded px-1.5 text-xs tabular-nums sm:inline">
            {t('filters.matched', { matched, total: hikes.length })}
          </span>
          <Button variant="ghost" size="icon-lg" className="size-10" onClick={clearFilters} aria-label={t('filters.clear')} title={t('filters.clear')}>
            <X />
          </Button>
        </>
      )}
    </div>
  )
}

function FilterSheet({ hikes, userId, matched }: Omit<Props, 'className'>) {
  const { t } = useTranslation()
  const picture = usePicture()
  const { filters, setFilters, clearFilters } = useHikeFilters()

  // Labels by how often they are used; people by name.
  const { labels, people } = useMemo(() => {
    const labelCounts = new Map<string, number>()
    const people = new Map<string, Person>()
    for (const h of hikes) {
      for (const l of h.labels) labelCounts.set(l, (labelCounts.get(l) ?? 0) + 1)
      for (const p of hikePeople(h, userId)) people.set(p.id, p)
    }
    return {
      labels: [...labelCounts].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([l]) => l),
      people: [...people.values()].sort((a, b) => displayName(a).localeCompare(displayName(b))),
    }
  }, [hikes, userId])

  function toggle(key: 'labels' | 'people', value: string) {
    const list = filters[key]
    setFilters({ [key]: list.includes(value) ? list.filter((v) => v !== value) : [...list, value] })
  }

  return (
    <SheetContent className="overflow-y-auto">
      <SheetHeader>
        <SheetTitle>{t('filters.title')}</SheetTitle>
        <SheetDescription>
          {t('filters.matchedHikes', { matched, count: hikes.length })}
        </SheetDescription>
      </SheetHeader>

      <div className="space-y-6 px-4">
        <Chips label={t('filters.show')} hint={t('filters.showHint')}>
          {(['all', 'done', 'planned'] as const).map((value) => (
            <Chip key={value} pressed={filters.status === value} onClick={() => setFilters({ status: value })}>
              {t(`filters.status.${value}`)}
            </Chip>
          ))}
        </Chips>
        <Range
          label={t('hikes.columns.date')}
          type="date"
          min={filters.from}
          max={filters.to}
          onChange={(from, to) => setFilters({ from, to })}
        />
        <NumberRange
          label={t('filters.distanceKm')}
          min={filters.minKm}
          max={filters.maxKm}
          onChange={(minKm, maxKm) => setFilters({ minKm, maxKm })}
        />
        <NumberRange
          label={t('filters.gainM')}
          min={filters.minGainM}
          max={filters.maxGainM}
          onChange={(minGainM, maxGainM) => setFilters({ minGainM, maxGainM })}
        />
        {labels.length > 0 && (
          <Chips label={t('hikes.columns.labels')} hint={t('filters.labelsHint')}>
            {labels.map((l) => (
              <Chip key={l} pressed={filters.labels.includes(l)} onClick={() => toggle('labels', l)}>
                {l}
              </Chip>
            ))}
          </Chips>
        )}
        {people.length > 0 && (
          <Chips label={t('filters.with')} hint={t('filters.withHint')}>
            {people.map((p) => (
              <Chip key={p.id} pressed={filters.people.includes(p.id)} onClick={() => toggle('people', p.id)}>
                <PersonAvatar person={{ id: p.id, avatarId: p.avatarId, name: displayName(p) }} src={picture(p)} className="-ml-1 size-4" />
                {displayName(p)}
              </Chip>
            ))}
          </Chips>
        )}
      </div>

      <SheetFooter>
        <Button variant="outline" onClick={clearFilters} disabled={activeFilterCount(filters) === 0}>
          {t('filters.clearAll')}
        </Button>
      </SheetFooter>
    </SheetContent>
  )
}

function Range({
  label,
  type,
  min,
  max,
  onChange,
}: {
  label: string
  type: 'date' | 'number'
  min: string
  max: string
  onChange: (min: string, max: string) => void
}) {
  const { t } = useTranslation()
  return (
    // Fieldsets default to min-width: min-content, which would keep the date inputs from shrinking.
    <fieldset className="min-w-0 space-y-2">
      <legend className="text-sm font-medium">{label}</legend>
      {/* Two dates do not fit side by side on a phone. */}
      <div className={cn('flex items-center gap-2', type === 'date' && 'max-sm:flex-col max-sm:items-stretch')}>
        <FloatingInput
          label={t('filters.from')}
          type={type}
          value={min}
          onChange={(e) => onChange(e.target.value, max)}
          aria-label={t('filters.fromAria', { label })}
          min={0}
          className="min-w-0 flex-1"
        />
        <span className={cn('text-muted-foreground', type === 'date' && 'max-sm:hidden')}>–</span>
        <FloatingInput
          label={t('filters.to')}
          type={type}
          value={max}
          onChange={(e) => onChange(min, e.target.value)}
          aria-label={t('filters.toAria', { label })}
          min={0}
          className="min-w-0 flex-1"
        />
      </div>
    </fieldset>
  )
}

function NumberRange({
  label,
  min,
  max,
  onChange,
}: {
  label: string
  min: number | null
  max: number | null
  onChange: (min: number | null, max: number | null) => void
}) {
  const parse = (v: string) => (v === '' || Number.isNaN(Number(v)) ? null : Number(v))
  return (
    <Range
      label={label}
      type="number"
      min={min?.toString() ?? ''}
      max={max?.toString() ?? ''}
      onChange={(a, b) => onChange(parse(a), parse(b))}
    />
  )
}

function Chips({ label, hint, children }: { label: string; hint: string; children: ReactNode }) {
  return (
    <div className="space-y-2">
      <Label asChild>
        <p>
          {label} <span className="text-muted-foreground text-xs font-normal">{hint}</span>
        </p>
      </Label>
      <div className="flex flex-wrap gap-1.5">{children}</div>
    </div>
  )
}

function Chip({ pressed, onClick, children }: { pressed: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={onClick}
      className={cn(
        'hover:bg-muted focus-visible:ring-ring/50 flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium outline-none focus-visible:ring-3',
        pressed && 'border-primary bg-primary text-primary-foreground hover:bg-primary/90',
      )}
    >
      {children}
    </button>
  )
}
