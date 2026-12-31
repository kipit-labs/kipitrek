import { useInfiniteQuery } from '@tanstack/react-query'
import { MessageCircle } from 'lucide-react'
import { Trans, useTranslation } from 'react-i18next'
import { Link } from 'react-router'

import { Button } from '@kipit-labs/kipitidy/button'
import { PersonAvatar } from '@kipit-labs/kipitidy/person-avatar'
import { Skeleton } from '@kipit-labs/kipitidy/skeleton'
import { KudosButton, usePicture } from '@kipit-labs/social'
import { displayName } from '@/features/account/displayName'
import { useMe } from '@/lib/auth'
import type { Hike } from '@/features/hikes/api'
import { conditionIcons, conditionLabel, conditionOf, tempRange, weatherDetails } from '@/features/hikes/weather'
import { api } from '@/lib/api'
import { formatDate, formatDistance, formatDuration, formatElevation } from '@/lib/format'
import { PageHeader } from '@/features/layout/PageHeader'

type FeedPage = { hikes: Hike[]; next: string | null }

function useFeed() {
  return useInfiniteQuery({
    queryKey: ['hikes', 'feed'],
    queryFn: ({ pageParam }) => api<FeedPage>(pageParam ? `/feed?after=${encodeURIComponent(pageParam)}` : '/feed'),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next,
  })
}

/** Friends' recent hikes and the ones you were tagged on, newest first. */
export function FeedPage() {
  const { t } = useTranslation()
  const feed = useFeed()
  const me = useMe()
  const hikes = feed.data?.pages.flatMap((p) => p.hikes) ?? []

  return (
    <div className="flex h-full flex-col">
      <PageHeader crumbs={[{ label: t('nav.activity') }]} />
      <main data-page-scroll className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-2xl space-y-3 p-4">
          {feed.isLoading ? (
            Array.from({ length: 3 }, (_, i) => <Skeleton key={i} className="h-28 w-full" />)
          ) : hikes.length === 0 ? (
            <div className="text-muted-foreground space-y-2 py-12 text-center text-sm">
              <p>{t('feed.empty')}</p>
              <p>
                <Trans i18nKey="feed.emptyHint" components={{ friends: <Link to="/friends" className="text-foreground underline" /> }} />
              </p>
            </div>
          ) : (
            <>
              {hikes.map((h) => (
                <FeedCard key={h.id} hike={h} viewerId={me.data?.id} />
              ))}
              {feed.hasNextPage && (
                <Button variant="outline" className="w-full" onClick={() => feed.fetchNextPage()} disabled={feed.isFetchingNextPage}>
                  {feed.isFetchingNextPage ? t('common.loading') : t('common.showMore')}
                </Button>
              )}
            </>
          )}
        </div>
      </main>
    </div>
  )
}

function FeedCard({ hike, viewerId }: { hike: Hike; viewerId: string | undefined }) {
  const { t } = useTranslation()
  const picture = usePicture()
  const others = (hike.participants ?? []).filter((p) => p.id !== viewerId)
  const taggedMe = hike.participants?.some((p) => p.id === viewerId) ?? false
  const stats = [
    formatDistance(hike.distanceM),
    t('hike.gainValue', { value: formatElevation(hike.elevationGainM) }),
    hike.durationS > 0 ? formatDuration(hike.movingS ?? hike.durationS) : null,
  ].filter(Boolean)
  const WeatherIcon = hike.weather && conditionIcons[conditionOf(hike.weather.code)]

  return (
    <article className="bg-card space-y-2 rounded-xl border p-4">
      {hike.owner && (
        <div className="flex items-center gap-2 text-sm">
          <Link to={`/u/${hike.owner.id}`} className="flex min-w-0 items-center gap-2 hover:underline">
            <PersonAvatar person={{ id: hike.owner.id, avatarId: hike.owner.avatarId, name: displayName(hike.owner) }} src={picture(hike.owner)} className="size-7" />
            <span className="truncate font-medium">{displayName(hike.owner)}</span>
          </Link>
          <span className="text-muted-foreground ml-auto shrink-0 text-xs">{formatDate(hike.startedAt ?? hike.createdAt)}</span>
        </div>
      )}
      <Link to={`/hikes/${hike.id}`} className="block text-base font-semibold hover:underline">
        {hike.name}
      </Link>
      <p className="text-muted-foreground flex flex-wrap items-center gap-x-1.5 text-sm tabular-nums">
        {stats.join('\u2003')}
        {hike.weather && WeatherIcon && (
          <span className="inline-flex items-center gap-1" title={weatherDetails(hike.weather)}>
           &emsp;<WeatherIcon className="size-4" aria-label={conditionLabel(conditionOf(hike.weather.code))} /> {tempRange(hike.weather)}
          </span>
        )}
      </p>
      {(taggedMe || others.length > 0) && (
        <p className="text-muted-foreground text-xs">
          {others.length === 0
            ? t('feed.withYou')
            : t(taggedMe ? 'feed.withYouAnd' : 'feed.with', { names: others.map(displayName).join(', ') })}
        </p>
      )}
      <div className="flex items-center gap-3 pt-1">
        <KudosButton path={`/api/hikes/${hike.id}`} kudos={hike.interactions?.kudos ?? 0} kudoed={hike.interactions?.kudoed ?? false} />
        <Link to={`/hikes/${hike.id}#comments`} className="text-muted-foreground inline-flex items-center gap-1 text-sm hover:underline">
          <MessageCircle className="size-4" />
          {hike.interactions?.comments ? hike.interactions.comments : t('comments.comment')}
        </Link>
      </div>
      {hike.labels.length > 0 && (
        <ul className="flex flex-wrap gap-1.5">
          {hike.labels.map((l) => (
            <li key={l} className="bg-secondary text-secondary-foreground rounded-full px-2 py-0.5 text-xs font-medium">
              {l}
            </li>
          ))}
        </ul>
      )}
    </article>
  )
}
