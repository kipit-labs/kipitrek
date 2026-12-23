import { Check, Copy } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@kipit-labs/kipitidy/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@kipit-labs/kipitidy/card'
import { FloatingInput } from '@kipit-labs/kipitidy/floating-input'
import { PersonRow } from '@kipit-labs/kipitidy/person-row'
import { Skeleton } from '@kipit-labs/kipitidy/skeleton'
import { ConnectionsList, FriendButton, PersonLink, useNotJoined, usePicture, useProfile } from '@kipit-labs/social'
import { displayName } from '@/features/account/displayName'
import { useMe } from '@/lib/auth'
import { PageHeader } from '@/features/layout/PageHeader'
import { ApiError } from '@/lib/api'

export function FriendsPage() {
  const { t } = useTranslation()

  return (
    <div className="flex h-full flex-col">
      <PageHeader crumbs={[{ label: t('nav.friends') }]} />
      <main data-page-scroll className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-2xl space-y-4 p-4">
          <MyIdCard />
          <AddByIdCard />
          <ConnectionsList />
        </div>
      </main>
    </div>
  )
}

function MyIdCard() {
  const { t } = useTranslation()
  const me = useMe()
  const [copied, setCopied] = useState(false)
  const id = me.data?.id ?? ''

  function copy() {
    navigator.clipboard.writeText(id).then(
      () => {
        setCopied(true)
        setTimeout(() => setCopied(false), 2000)
      },
      () => toast.error(t('friends.copyFailed')),
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('friends.yourId')}</CardTitle>
        <CardDescription>{t('friends.yourIdDescription')}</CardDescription>
      </CardHeader>
      <CardContent className="flex items-center gap-2">
        <code className="bg-muted min-w-0 flex-1 truncate rounded-md px-3 py-2 font-mono text-sm select-all">{id}</code>
        <Button variant="outline" onClick={copy} disabled={!id}>
          {copied ? <Check /> : <Copy />}
          {copied ? t('admin.copied') : t('admin.copy')}
        </Button>
      </CardContent>
    </Card>
  )
}

const uuidPattern = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/i

/** Looks up a user by the ID a friend shared, or by a pasted profile link. */
function AddByIdCard() {
  const { t } = useTranslation()
  const me = useMe()
  const notJoined = useNotJoined()
  const picture = usePicture()
  const [input, setInput] = useState('')
  const id = input.match(uuidPattern)?.[0].toLowerCase()
  const profile = useProfile(id && id !== me.data?.id ? id : undefined)

  let result: ReactNode = null
  if (id === me.data?.id) {
    result = <p className="text-muted-foreground text-sm">{t('friends.ownId')}</p>
  } else if (profile.error) {
    const notFound = profile.error instanceof ApiError && profile.error.status === 404
    result = (
      <p className="text-muted-foreground text-sm">{notFound ? t('friends.idNotFound') : t('friends.lookupFailed')}</p>
    )
  } else if (profile.data) {
    result = (
      <div className="flex items-center gap-3">
        <PersonLink person={profile.data.user} className="min-w-0 flex-1 hover:underline">
          <PersonRow
            person={{ id: profile.data.user.id, name: displayName(profile.data.user) }}
            src={picture(profile.data.user)}
            meta={notJoined(profile.data.user)}
          />
        </PersonLink>
        <FriendButton person={profile.data.user} relation={profile.data.relation} />
      </div>
    )
  } else if (id) {
    result = <Skeleton className="h-9" />
  } else if (input.trim()) {
    result = <p className="text-muted-foreground text-sm">{t('friends.notAnId')}</p>
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('friends.addTitle')}</CardTitle>
        <CardDescription>{t('friends.addDescription')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <FloatingInput
          label={t('friends.idLabel')}
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder={t('friends.idPlaceholder')}
          spellCheck={false}
          autoComplete="off"
        />
        {result}
      </CardContent>
    </Card>
  )
}
