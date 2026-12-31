import { ChevronRight, Clock, Link2, Lock, MoveUpRight, Pencil, Route } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { toast } from 'sonner'

import { Button } from '@kipit-labs/kipitidy/button'
import { Card, CardContent, CardHeader, CardTitle } from '@kipit-labs/kipitidy/card'
import { usePageTitle } from '@kipit-labs/kipitidy/page-title'
import { Skeleton } from '@kipit-labs/kipitidy/skeleton'
import { ProfileHeader, useProfile, type Profile } from '@kipit-labs/social'
import { displayName } from '@/features/account/displayName'
import { doneHikes, type Hike } from '@/features/hikes/api'
import { useEstimate } from '@/features/hikes/useEstimate'
import { HikesMapView } from '@/features/hikes/HikesMapView'
import { TaggedBy } from '@/features/hikes/TaggedBy'
import { ApiError } from '@/lib/api'
import { formatDate, formatDistance, formatDuration, formatElevation } from '@/lib/format'
import { PageHeader } from '@/features/layout/PageHeader'

import { useUserCard, useUserHikes, useUserTracks } from './useSocial'

export function UserProfilePage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const profile = useProfile(id)
  const canView = profile.data?.canView ?? false
  const hikes = useUserHikes(id, canView)
  const tracks = useUserTracks(id, canView)

  const notFound = profile.error instanceof ApiError && profile.error.status === 404
  const name = profile.data ? displayName(profile.data.user) : null
  usePageTitle(notFound ? t('profile.notFound') : (name ?? undefined))

  return (
    <div className="flex h-full flex-col">
      <PageHeader crumbs={[{ label: name ?? t('nav.profile') }]} />
      <div data-page-scroll className="flex-1 overflow-y-auto">
        {notFound ? (
          <EmptyState icon={<Lock />} title={t('profile.notFound')}>
            {t('profile.notFoundDescription')}
          </EmptyState>
        ) : (
          <div className="mx-auto max-w-5xl space-y-4 p-4">
            {profile.data ? <ProfileCard profile={profile.data} /> : <Skeleton className="h-28" />}
            {/* Hidden hikes: the header says why. */}
            {canView && (
              <>
                <Totals hikes={hikes.data} />
                <Card className="gap-0 overflow-hidden py-0">
                  <div className="h-[45vh] min-h-72">
                    <HikesMapView hikes={hikes.data ?? []} tracks={tracks.data} userId={id} />
                  </div>
                </Card>
                <HikeList hikes={hikes.data} userId={id} />
              </>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

function ProfileCard({ profile }: { profile: Profile }) {
  const { t } = useTranslation()
  const { user, relation, visibility } = profile
  const card = useUserCard(user.id)

  function copyLink() {
    navigator.clipboard.writeText(`${location.origin}${import.meta.env.BASE_URL}u/${user.id}`).then(
      () => toast.success(t('profile.linkCopied')),
      () => toast.error(t('profile.copyFailed')),
    )
  }

  return (
    <Card>
      <CardContent>
        <ProfileHeader
          profile={profile}
          meta={card.data?.joined && t('profile.hikingSince', { date: formatDate(card.data.createdAt) })}
          actions={
            <>
              {visibility === 'public' && (
                <Button variant="outline" onClick={copyLink}>
                  <Link2 />
                  {t('profile.copyLink')}
                </Button>
              )}
              {relation === 'self' && (
                <Button asChild variant="outline">
                  <Link to="/settings">
                    <Pencil />
                    {t('profile.edit')}
                  </Link>
                </Button>
              )}
            </>
          }
        />
      </CardContent>
    </Card>
  )
}

function EmptyState({ icon, title, children }: { icon: React.ReactNode; title: string; children: React.ReactNode }) {
  return (
    <div className="text-muted-foreground mx-auto flex max-w-sm flex-col items-center gap-2 px-4 py-16 text-center [&>svg]:size-8">
      {icon}
      <p className="text-foreground text-lg font-semibold">{title}</p>
      <p className="text-sm">{children}</p>
    </div>
  )
}

function Totals({ hikes }: { hikes: Hike[] | undefined }) {
  const { t } = useTranslation()
  const totals = useMemo(() => {
    const list = doneHikes(hikes ?? [])
    return {
      count: list.length,
      distance: list.reduce((s, h) => s + h.distanceM, 0),
      elevation: list.reduce((s, h) => s + h.elevationGainM, 0),
    }
  }, [hikes])
  const loading = !hikes

  return (
    <dl className="grid grid-cols-3 gap-2 sm:gap-4">
      <Stat label={t('nav.hikes')} value={loading ? '…' : String(totals.count)} />
      <Stat label={t('hike.distance')} value={loading ? '…' : formatDistance(totals.distance)} />
      <Stat label={t('hike.elevationGain')} value={loading ? '…' : formatElevation(totals.elevation)} />
    </dl>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="bg-card rounded-xl border px-3 py-3 text-center">
      <dt className="text-muted-foreground text-xs tracking-wide uppercase">{label}</dt>
      <dd className="text-xl font-semibold tabular-nums">{value}</dd>
    </div>
  )
}

function HikeList({ hikes, userId }: { hikes: Hike[] | undefined; userId: string }) {
  const { t } = useTranslation()
  const estimate = useEstimate()
  if (hikes && hikes.length === 0) {
    return <p className="text-muted-foreground py-8 text-center text-sm">{t('profile.noHikes')}</p>
  }
  return (
    <Card className="gap-0 pb-0">
      <CardHeader className="pb-4">
        <CardTitle>{t('nav.hikes')}</CardTitle>
      </CardHeader>
      <ul className="divide-y border-t">
        {hikes
          ? hikes.map((h) => (
              <li key={h.id}>
                <Link to={`/hikes/${h.id}`} className="hover:bg-muted/50 flex items-center gap-3 px-6 py-3">
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium">{h.name}</p>
                    <TaggedBy hike={h} userId={userId} link={false} />
                    <p className="text-muted-foreground flex flex-wrap gap-x-3 text-xs tabular-nums">
                      {h.startedAt && <span>{formatDate(h.startedAt)}</span>}
                      <span className="inline-flex items-center gap-1">
                        <Route className="size-3" />
                        {formatDistance(h.distanceM)}
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <MoveUpRight className="size-3" />
                        {formatElevation(h.elevationGainM)}
                      </span>
                      {h.planned ? (
                        <span className="inline-flex items-center gap-1" title={estimate.note}>
                          <Clock className="size-3" />~{formatDuration(estimate.durationS(h))}
                        </span>
                      ) : (
                        <span className="inline-flex items-center gap-1">
                          <Clock className="size-3" />
                          {formatDuration(h.durationS)}
                        </span>
                      )}
                    </p>
                  </div>
                  <ChevronRight className="text-muted-foreground size-4 shrink-0" />
                </Link>
              </li>
            ))
          : Array.from({ length: 3 }, (_, i) => (
              <li key={i} className="px-6 py-3">
                <Skeleton className="h-9" />
              </li>
            ))}
      </ul>
    </Card>
  )
}
