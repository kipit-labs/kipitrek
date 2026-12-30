import { Bell } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'

import { Button } from '@kipit-labs/kipitidy/button'
import { PersonAvatar } from '@kipit-labs/kipitidy/person-avatar'
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@kipit-labs/kipitidy/popover'
import { Skeleton } from '@kipit-labs/kipitidy/skeleton'
import { useErrorToast } from '@kipit-labs/accounts'
import { usePicture } from '@kipit-labs/social'
import { displayName } from '@/features/account/displayName'
import { errorMessage } from '@/lib/errors'
import { formatRelative } from '@/lib/format'
import { cn } from '@/lib/utils'

import { useMarkRead, useNotifications, useUnreadCount, type Notification } from './api'

/** The bell, with how many notifications are unread, opening the list of them. */
export function NotificationBell({ variant = 'ghost', className }: { variant?: 'ghost' | 'outline'; className?: string }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const unread = useUnreadCount().data ?? 0

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant={variant}
          size="icon-sm"
          className={cn('relative shrink-0', className)}
          aria-label={unread > 0 ? t('notifications.unread', { count: unread }) : t('notifications.title')}
        >
          <Bell />
          {unread > 0 && (
            <span
              aria-hidden
              className="bg-primary text-primary-foreground absolute -top-1 -right-1 min-w-4 rounded-full px-1 text-center text-[10px] leading-4 font-medium tabular-nums"
            >
              {unread > 99 ? '99+' : unread}
            </span>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent aria-label={t('notifications.title')} align="end" collisionPadding={8} className="w-88 max-w-[calc(100vw-1rem)] gap-0 p-0">
        <NotificationList onLeave={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  )
}

// Mounted when the popover opens: the list is read then.
function NotificationList({ onLeave }: { onLeave: () => void }) {
  const { t } = useTranslation()
  const list = useNotifications()
  const failed = useErrorToast()()
  const markRead = useMarkRead()
  const items = list.data?.pages.flatMap((p) => p.notifications) ?? []

  return (
    <>
      <div className="flex min-h-12 items-center justify-between gap-2 border-b px-3 py-2">
        <PopoverTitle>{t('notifications.title')}</PopoverTitle>
        {items.some((n) => !n.read) && (
          <Button
            variant="ghost"
            size="sm"
            disabled={markRead.isPending}
            onClick={() => markRead.mutate({ until: items[0].at }, { onError: failed })}
          >
            {t('notifications.markAllRead')}
          </Button>
        )}
      </div>
      <div className="max-h-[min(24rem,60svh)] overflow-y-auto p-1">
        {list.isPending ? (
          <div className="space-y-2 p-2">
            {Array.from({ length: 3 }, (_, i) => (
              <Skeleton key={i} className="h-10 w-full" />
            ))}
          </div>
        ) : list.isError && items.length === 0 ? (
          <p role="alert" className="text-destructive p-4 text-center text-sm">
            {errorMessage(list.error, t('notifications.loadFailed'))}
          </p>
        ) : items.length === 0 ? (
          <p className="text-muted-foreground px-4 py-8 text-center text-sm">{t('notifications.empty')}</p>
        ) : (
          <>
            <ul>
              {items.map((n) => (
                <li key={n.id}>
                  <Item
                    notification={n}
                    onOpen={() => {
                      if (!n.read) markRead.mutate({ id: n.id, until: n.at })
                      onLeave()
                    }}
                  />
                </li>
              ))}
            </ul>
            {list.hasNextPage && (
              <Button variant="ghost" className="w-full" disabled={list.isFetchingNextPage} onClick={() => list.fetchNextPage()}>
                {list.isFetchingNextPage ? t('common.loading') : t('common.showMore')}
              </Button>
            )}
          </>
        )}
      </div>
    </>
  )
}

function Item({ notification: n, onOpen }: { notification: Notification; onOpen: () => void }) {
  const { t } = useTranslation()
  const picture = usePicture()
  const name = displayName(n.actor)
  return (
    <Link
      to={target(n)}
      onClick={onOpen}
      className="hover:bg-accent focus-visible:ring-ring flex items-start gap-2.5 rounded-md p-2 text-sm outline-none focus-visible:ring-2"
    >
      <PersonAvatar person={{ id: n.actor.id, avatarId: n.actor.avatarId, name }} src={picture(n.actor)} className="size-8 shrink-0" />
      <span className="min-w-0 flex-1">
        <span className={cn('block wrap-break-word', !n.read && 'font-medium')}>
          {n.actors > 1
            ? t(`notifications.${n.type as 'kudos' | 'comment'}More`, { name, count: n.actors - 1, hike: n.hike?.name })
            : t(`notifications.${n.type}`, { name, hike: n.hike?.name })}
        </span>
        <span className="text-muted-foreground text-xs">{formatRelative(n.at)}</span>
      </span>
      {!n.read && (
        <span className="bg-primary mt-1.5 size-2 shrink-0 rounded-full">
          <span className="sr-only">{t('notifications.new')}</span>
        </span>
      )}
    </Link>
  )
}

function target(n: Notification): string {
  if (n.type === 'comment') return `/hikes/${n.hike?.id}#comments`
  if (n.hike) return `/hikes/${n.hike.id}`
  return n.type === 'friend_request' ? '/friends' : `/u/${n.actor.id}`
}
