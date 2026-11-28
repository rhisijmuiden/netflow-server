import { useEffect, useState, type ReactNode } from 'react'
import { NavLink, Outlet } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { setLanguage } from '../i18n'
import { useAsync, useTheme, useTick } from '../hooks'
import { api } from '../api'
import { InfoDialog } from './InfoDialog'
import { PasswordDialog } from './PasswordDialog'
import { useAuth } from '../auth'
import {
  IconAudit, IconBackup, IconBell, IconExporters, IconInfo, IconKey, IconLogout, IconMail, IconMoon, IconOverview, IconSearch, IconSettings, IconSun, IconUsers, Logo,
} from './Icons'

function Item({ to, icon, children, badge }: { to: string; icon: ReactNode; children: ReactNode; badge?: ReactNode }) {
  return (
    <NavLink
      to={to}
      end={to === '/'}
      className={({ isActive }) =>
        `flex items-center gap-3 min-h-10 px-3 rounded-lg no-underline ${
          isActive ? 'bg-surface-2 text-fg font-medium [&_svg]:text-accent' : 'text-soft hover:text-fg'
        }`
      }
    >
      {icon}
      <span className="grow">{children}</span>
      {badge}
    </NavLink>
  )
}

function Section({ children }: { children: ReactNode }) {
  return <span className="text-[11px] font-semibold tracking-wider uppercase text-muted px-3 pt-4 pb-1">{children}</span>
}

export function Layout() {
  const { t, i18n } = useTranslation()
  const [theme, setTheme] = useTheme()
  const [infoOpen, setInfoOpen] = useState(false)
  const [pwOpen, setPwOpen] = useState(false)
  const { session, logout } = useAuth()
  const info = useAsync(() => api.info(), [])
  const tick = useTick(60_000)
  const [changed, setChanged] = useState(0)
  useEffect(() => {
    const on = () => setChanged((n) => n + 1)
    window.addEventListener('nfs:alerts-changed', on)
    return () => window.removeEventListener('nfs:alerts-changed', on)
  }, [])
  const counts = useAsync(() => api.alertCounts(), [tick, changed])
  const urgent = (counts.data?.open.critical ?? 0) + (counts.data?.open.warning ?? 0)
  const badge = urgent > 0 ? (
    <span
      className="min-w-5 h-5 px-1.5 rounded-full grid place-items-center text-[11px] font-semibold text-white"
      style={{ background: counts.data?.open.critical ? 'var(--danger)' : 'var(--warning)' }}
      aria-label={t('alerts.badge', { count: urgent })}
    >
      {urgent > 99 ? '99+' : urgent}
    </span>
  ) : undefined

  return (
    <div className="min-h-screen flex flex-wrap">
      <nav aria-label="Main menu" className="flex-[1_1_248px] max-w-full lg:max-w-[272px] box-border bg-sidebar border-r border-line p-4 flex flex-col gap-1">
        <div className="flex items-center gap-2.5 px-2 pb-4">
          <Logo />
          <div className="flex flex-col">
            <span className="font-display font-bold text-[17px]">Netflow Server</span>
            <span className="text-[11px] text-muted">{t('brand.tagline')}</span>
          </div>
        </div>

        <Section>{t('nav.monitoring')}</Section>
        <Item to="/" icon={<IconOverview />}>{t('nav.overview')}</Item>
        <Item to="/ip" icon={<IconSearch />}>{t('nav.ipLookup')}</Item>
        <Item to="/alerts" icon={<IconBell />} badge={badge}>{t('nav.alerts')}</Item>
        <Item to="/exporters" icon={<IconExporters />}>{t('nav.exporters')}</Item>

        <Section>{t('nav.admin')}</Section>
        <Item to="/users" icon={<IconUsers />}>{t('nav.users')}</Item>
        <Item to="/mail" icon={<IconMail />}>{t('nav.mail')}</Item>
        <Item to="/audit" icon={<IconAudit />}>{t('nav.audit')}</Item>
        <Item to="/backup" icon={<IconBackup />}>{t('nav.backup')}</Item>
        <Item to="/settings" icon={<IconSettings />}>{t('nav.settings')}</Item>

        <div className="grow min-h-6" />

        <div className="flex items-center gap-2 px-1 pb-2">
          <div className="seg" role="group" aria-label={t('lang.label')}>
            <button type="button" aria-pressed={i18n.language === 'en'} onClick={() => setLanguage('en')}>EN</button>
            <button type="button" aria-pressed={i18n.language === 'nl'} onClick={() => setLanguage('nl')}>NL</button>
          </div>
          <button
            type="button"
            className="btn !min-h-10 !px-2.5"
            aria-label={t('theme.toggle')}
            onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
          >
            {theme === 'dark' ? <IconSun /> : <IconMoon />}
          </button>
        </div>

        <div className="flex items-center gap-1 px-1 pb-2">
          <span className="grid place-items-center h-8 w-8 rounded-full bg-surface-2 text-accent font-semibold text-[13px] uppercase shrink-0" aria-hidden="true">
            {session.user.slice(0, 1)}
          </span>
          <span className="grow min-w-0 truncate text-[13px] text-soft px-1" title={t('auth.signedInAs', { user: session.user })}>{session.user}</span>
          <button type="button" className="btn !min-h-10 !px-2.5" aria-label={t('auth.changePassword')} title={t('auth.changePassword')} onClick={() => setPwOpen(true)}>
            <IconKey />
          </button>
          <button type="button" className="btn !min-h-10 !px-2.5" aria-label={t('auth.logout')} title={t('auth.logout')} onClick={logout}>
            <IconLogout />
          </button>
        </div>

        <button
          type="button"
          onClick={() => setInfoOpen(true)}
          className="flex items-center gap-3 min-h-13 px-3 py-2 rounded-[10px] border border-line bg-surface text-fg text-left cursor-pointer"
        >
          <IconInfo className="text-accent" />
          <span className="flex flex-col grow">
            <span className="font-semibold text-[13px]">{t('nav.info')}</span>
            <span className="text-[11px] text-muted">
              {info.data ? `v${info.data.version} · ${info.data.channel === 'test' ? 'Test' : 'Production'}` : '…'}
            </span>
          </span>
        </button>
      </nav>

      <main className="flex-[999_1_560px] min-w-0 box-border px-4 sm:px-8 py-6 flex flex-col gap-5">
        <Outlet />
      </main>

      {infoOpen && <InfoDialog onClose={() => setInfoOpen(false)} />}
      {pwOpen && <PasswordDialog onClose={() => setPwOpen(false)} />}
    </div>
  )
}
