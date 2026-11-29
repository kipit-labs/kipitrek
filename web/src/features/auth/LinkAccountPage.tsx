import { useQuery } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'

import { Button } from '@kipit-labs/kipitidy/button'
import { CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@kipit-labs/kipitidy/card'
import { FloatingInput } from '@kipit-labs/kipitidy/floating-input'
import { ApiError } from '@/lib/api'
import { errorMessage } from '@/lib/errors'

import { fetchPendingLink, providerHost } from './api'
import { AuthShell } from './AuthShell'
import { useCancelLink, useConfig, useLinkAccount } from './useAuth'

/**
 * The provider's sign-in has the email of an account made here: the person proves it is theirs with its password
 * before the two are linked, or chooses not to. The provider doesn't verify emails, so the email alone proves nothing.
 */
export function LinkAccountPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const pending = useQuery({ queryKey: ['auth', 'link'], queryFn: fetchPendingLink, retry: false, staleTime: Infinity })
  const issuer = useConfig().data?.oidc
  const link = useLinkAccount()
  const cancel = useCancelLink()
  const [password, setPassword] = useState('')

  if (pending.isPending) return null
  if (!pending.data) {
    return (
      <AuthShell>
        <CardHeader>
          <CardTitle>{t('auth.link.expiredTitle')}</CardTitle>
          <CardDescription>{t('errors.link_expired')}</CardDescription>
        </CardHeader>
        <CardFooter className="mt-6">
          <Button asChild size="lg" className="h-11 w-full rounded-xl">
            <Link to="/login" replace>
              {t('common.signIn')}
            </Link>
          </Button>
        </CardFooter>
      </AuthShell>
    )
  }

  const email = pending.data.email
  const wrong = link.error instanceof ApiError && link.error.code === 'invalid_credentials'

  function onSubmit(e: FormEvent) {
    e.preventDefault()
    link.mutate(password, { onSuccess: () => navigate('/', { replace: true }) })
  }

  return (
    <AuthShell>
      <CardHeader>
        <CardTitle>{t('auth.link.title')}</CardTitle>
        <CardDescription>
          <Trans
            i18nKey="auth.link.description"
            values={{ email, provider: issuer ? providerHost(issuer) : '' }}
            components={{ email: <span className="text-foreground font-medium break-all" /> }}
          />
        </CardDescription>
      </CardHeader>
      <form onSubmit={onSubmit}>
        <CardContent className="space-y-4">
          {/* Lets password managers fill in this account's password. */}
          <input type="email" autoComplete="username" value={email} readOnly hidden />
          <FloatingInput
            id="password"
            label={t('common.password')}
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            aria-invalid={wrong || undefined}
          />
          {link.error && (
            <p role="alert" className="text-destructive text-sm">
              {wrong ? t('auth.link.wrongPassword') : errorMessage(link.error, t('errors.generic'))}
            </p>
          )}
        </CardContent>
        <CardFooter className="mt-6 flex-col gap-3">
          <Button type="submit" size="lg" className="h-11 w-full rounded-xl" disabled={link.isPending || cancel.isPending}>
            {link.isPending && <Loader2 className="animate-spin" aria-hidden />}
            {t('auth.link.submit')}
          </Button>
          <Button
            type="button"
            variant="ghost"
            className="w-full"
            disabled={link.isPending || cancel.isPending}
            onClick={() => cancel.mutate(undefined, { onSettled: () => navigate('/login', { replace: true }) })}
          >
            {t('auth.link.cancel')}
          </Button>
        </CardFooter>
      </form>
    </AuthShell>
  )
}
