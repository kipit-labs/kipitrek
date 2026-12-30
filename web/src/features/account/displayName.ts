import type { User } from '@/lib/auth'
import i18n from '@/i18n'

/** The fields needed to show someone: other users' emails are never sent. */
export type Person = Pick<User, 'id' | 'name' | 'picture' | 'avatarId'> & { email?: string }

/** The name to show for a user: their display name, else the local part of their email. */
export function displayName(user: Pick<Person, 'name' | 'email'>): string {
  return user.name || user.email?.split('@')[0] || i18n.t('common.unnamedHiker')
}
