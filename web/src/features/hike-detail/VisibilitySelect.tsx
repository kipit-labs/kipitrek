import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from '@kipit-labs/kipitidy/select'
import type { Visibility } from '@kipit-labs/social'
import type { Hike } from '@/features/hikes/api'
import { useUpdateHike } from '@/features/hikes/useHikes'
import { errorMessage } from '@/lib/errors'

// Radix keeps "" for "nothing picked".
const FOLLOW = 'profile'

/** Who sees the owner's hike: as many as their profile, or fewer. */
export function VisibilitySelect({ hike, profile }: { hike: Hike; profile: Visibility }) {
  const { t } = useTranslation()
  const update = useUpdateHike()
  // Everyone at most is no limit: the same as following the profile.
  const own = hike.visibility === 'private' || hike.visibility === 'friends' ? hike.visibility : FOLLOW

  return (
    <Select
      value={own}
      disabled={update.isPending}
      onValueChange={(v) =>
        update.mutate(
          { id: hike.id, visibility: v === FOLLOW ? '' : (v as Visibility) },
          {
            onSuccess: () => toast.success(t('settings.visibilityUpdated')),
            onError: (err) => toast.error(errorMessage(err, t('settings.visibilityFailed'))),
          },
        )
      }
    >
      <SelectTrigger size="sm" aria-label={t('hikeVisibility.label')}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectGroup>
          <SelectLabel>{t('hikeVisibility.hint')}</SelectLabel>
          <SelectItem value={FOLLOW}>
            {t('hikeVisibility.follow', { visibility: t(`visibility.${profile}`, { ns: 'social' }) })}
          </SelectItem>
          <SelectItem value="private">{t('hikeVisibility.private')}</SelectItem>
          {(profile !== 'private' || own === 'friends') && (
            <SelectItem value="friends">{t('hikeVisibility.friends')}</SelectItem>
          )}
        </SelectGroup>
      </SelectContent>
    </Select>
  )
}
