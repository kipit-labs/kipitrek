import { Share2 } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@kipit-labs/kipitidy/button'
import { CopyField } from '@kipit-labs/kipitidy/copy-button'
import { FloatingInput } from '@kipit-labs/kipitidy/floating-input'
import { PersonRow } from '@kipit-labs/kipitidy/person-row'
import { Section } from '@kipit-labs/kipitidy/section'
import { Skeleton } from '@kipit-labs/kipitidy/skeleton'
import { BlockButton, ConnectionsList, FriendButton, PersonLink, useNotJoined, usePicture, useProfile } from '@kipit-labs/social'
import { displayName } from '@/features/account/displayName'
import { PageHeader } from '@/features/layout/PageHeader'
import { ApiError } from '@/lib/api'
import { useMe } from '@/lib/auth'

/** Your requests and friends, then how to add one: your link to send, theirs to paste. */
export function FriendsPage() {
  const { t } = useTranslation()

  return (
    <div className="flex h-full flex-col">
      <PageHeader crumbs={[{ label: t('nav.friends') }]} />
      <main data-page-scroll className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-2xl space-y-4 px-4 py-6">
          <ConnectionsList />
          <AddFriend />
        </div>
      </main>
    </div>
  )
}

const uuidPattern = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/i

/** Your link to send, or a friend's to look them up by (a bare ID does too). */
function AddFriend() {
  const { t } = useTranslation()
  const me = useMe().data
  const notJoined = useNotJoined()
  const picture = usePicture()
  const [input, setInput] = useState('')
  const url = `${location.origin}${import.meta.env.BASE_URL}u/${me?.id}`
  const id = input.match(uuidPattern)?.[0].toLowerCase()
  const profile = useProfile(id && id !== me?.id ? id : undefined)

  let result: ReactNode = null
  if (id && id === me?.id) {
    result = <p className="text-muted-foreground text-sm">{t('friends.ownId')}</p>
  } else if (profile.error) {
    const notFound = profile.error instanceof ApiError && profile.error.status === 404
    result = (
      <p role="alert" className="text-muted-foreground text-sm">
        {notFound ? t('friends.notFound') : t('friends.lookupFailed')}
      </p>
    )
  } else if (profile.data) {
    const { user, relation } = profile.data
    result = (
      <div className="flex items-center gap-3">
        <PersonLink person={user} className="min-w-0 flex-1 hover:underline">
          <PersonRow person={{ ...user, name: displayName(user) }} src={picture(user)} meta={notJoined(user)} />
        </PersonLink>
        <FriendButton person={user} relation={relation} />
        {relation === 'blocked' && <BlockButton person={user} relation="blocked" />}
      </div>
    )
  } else if (id) {
    result = <Skeleton className="h-9" />
  } else if (input.trim()) {
    result = <p className="text-muted-foreground text-sm">{t('friends.notAnId')}</p>
  }

  return (
    <Section title={t('friends.addTitle')} description={t('friends.addDescription')}>
      <CopyField value={url} label={t('profile.copyLink')} onCopy={() => toast.success(t('profile.linkCopied'))} />
      {/* The phone's share sheet, where the browser has one (over https). */}
      {'share' in navigator && (
        // Closing the sheet rejects: nothing to say.
        <Button className="w-full" onClick={() => void navigator.share({ url }).catch(() => {})}>
          <Share2 data-icon="inline-start" />
          {t('friends.share')}
        </Button>
      )}
      <FloatingInput
        label={t('friends.idLabel')}
        value={input}
        onChange={(e) => setInput(e.target.value)}
        spellCheck={false}
        autoComplete="off"
      />
      {result}
    </Section>
  )
}
