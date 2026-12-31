import { ChevronDown, MessageCircle } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@kipit-labs/kipitidy/button'
import { CommentsPanel as Comments, useSocial } from '@kipit-labs/social'
import type { Hike } from '@/features/hikes/api'

/**
 * A hike's comments floating over the page, collapsed to a button by default.
 * Opens on its own when the page is reached through #comments.
 */
export function CommentsPanel({ hike }: { hike: Hike }) {
  const { t } = useTranslation()
  const { viewerId } = useSocial()
  const [open, setOpen] = useState(() => window.location.hash === '#comments')
  const count = hike.interactions?.comments ?? 0

  if (viewerId === undefined && count === 0) return null

  return (
    <div className="fixed right-4 bottom-[calc(var(--tab-bar-height,0px)+1rem)] z-30 flex flex-col items-end gap-2">
      {open && (
        <section
          aria-label={t('comments.title')}
          className="bg-background w-[min(24rem,calc(100vw-2rem))] rounded-xl border p-3 shadow-xl"
        >
          <Comments
            path={`/api/hikes/${hike.id}`}
            ownerId={hike.userId}
            plain
            className="max-h-[min(34rem,calc(100svh-7rem-var(--tab-bar-height,0px)))]"
          />
        </section>
      )}
      <Button className="rounded-full shadow-lg" aria-expanded={open} onClick={() => setOpen(!open)}>
        {open ? <ChevronDown /> : <MessageCircle />}
        {open ? t('comments.hide') : count > 0 ? `${t('comments.title')} (${count})` : t('comments.comment')}
      </Button>
    </div>
  )
}
