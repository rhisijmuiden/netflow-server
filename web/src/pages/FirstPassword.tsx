import { useTranslation } from 'react-i18next'
import { AuthShell } from '../components/AuthShell'
import { PasswordForm } from '../components/PasswordForm'

export function FirstPasswordPage({ user, onDone, onLogout }: { user: string; onDone: () => void; onLogout: () => void }) {
  const { t } = useTranslation()
  return (
    <AuthShell>
      <h1 className="m-0 font-display text-[22px] font-semibold">{t('auth.firstTitle')}</h1>
      <p className="mt-1 mb-5 text-muted">{t('auth.firstBody')}</p>
      <p className="mt-0 mb-4 text-[12px] text-soft">{t('auth.signedInAs', { user })}</p>
      <PasswordForm onDone={onDone} onCancel={onLogout} cancelLabel={t('auth.logout')} />
    </AuthShell>
  )
}
