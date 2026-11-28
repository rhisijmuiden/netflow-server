import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { setLanguage } from '../i18n'
import { useTheme } from '../hooks'
import { IconMoon, IconSun, Logo } from './Icons'

/** Full-screen frame for the login and first-password pages. */
export function AuthShell({ children }: { children: ReactNode }) {
  const { t, i18n } = useTranslation()
  const [theme, setTheme] = useTheme()
  return (
    <div className="min-h-screen box-border flex flex-col items-center justify-center gap-6 px-4 py-10 bg-bg bg-[radial-gradient(1200px_600px_at_50%_-10%,color-mix(in_srgb,var(--accent)_16%,transparent),transparent_70%)]">
      <div className="flex items-center gap-3">
        <Logo />
        <div className="flex flex-col">
          <span className="font-display font-bold text-[20px] leading-tight">Netflow Server</span>
          <span className="text-[12px] text-muted">{t('brand.tagline')}</span>
        </div>
      </div>
      <main className="card w-full max-w-[400px] box-border p-6 sm:p-8 shadow-[0_24px_60px_-20px_rgba(0,0,0,.45)]">{children}</main>
      <div className="flex items-center gap-2">
        <div className="seg" role="group" aria-label={t('lang.label')}>
          <button type="button" aria-pressed={i18n.language === 'en'} onClick={() => setLanguage('en')}>EN</button>
          <button type="button" aria-pressed={i18n.language === 'nl'} onClick={() => setLanguage('nl')}>NL</button>
        </div>
        <button type="button" className="btn !min-h-10 !px-2.5" aria-label={t('theme.toggle')} onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>
          {theme === 'dark' ? <IconSun /> : <IconMoon />}
        </button>
      </div>
    </div>
  )
}
