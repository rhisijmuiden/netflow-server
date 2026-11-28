import { useEffect, useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type NotifySettings } from '../api'
import { dateTime } from '../format'
import { PasswordInput } from '../components/PasswordInput'
import { IconMail } from '../components/Icons'

function Field({ label, hint, children, wide }: { label: string; hint?: string; children: (id: string) => ReactNode; wide?: boolean }) {
  const id = useId()
  return (
    <div className={`field min-w-0 ${wide ? 'sm:col-span-2' : ''}`}>
      <label htmlFor={id}>{label}</label>
      {children(id)}
      {hint && <span className="text-[12px] text-muted">{hint}</span>}
    </div>
  )
}

function Toggle({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label: string }) {
  return (
    <label className="inline-flex items-center gap-3 cursor-pointer select-none min-h-10">
      <span className="relative inline-block w-10 h-6 shrink-0">
        <input type="checkbox" className="peer sr-only" checked={checked} onChange={(e) => onChange(e.target.checked)} />
        <span className="absolute inset-0 rounded-full bg-surface-2 border border-line peer-checked:bg-accent peer-checked:border-accent transition-colors" />
        <span className="absolute top-1 left-1 h-4 w-4 rounded-full bg-fg peer-checked:translate-x-4 peer-checked:bg-on-accent transition-transform" />
      </span>
      <span className="font-medium">{label}</span>
    </label>
  )
}

const PORTS: Record<string, number> = { starttls: 587, tls: 465, none: 25 }

export function MailPage() {
  const { t, i18n } = useTranslation()
  const [s, setS] = useState<NotifySettings | null>(null)
  const [password, setPassword] = useState('')
  const [secret, setSecret] = useState('')
  const [to, setTo] = useState('')
  const [busy, setBusy] = useState<string | null>(null)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [loadErr, setLoadErr] = useState<string | null>(null)

  const load = (v: NotifySettings) => {
    setS({ ...v, base_url: v.base_url || window.location.origin })
    setTo((v.email.to ?? []).join(', '))
    setPassword('')
    setSecret('')
  }
  useEffect(() => {
    api.notifySettings().then(load).catch((e: Error) => setLoadErr(e.message))
  }, [])

  if (loadErr) return <p className="text-danger">{t('common.error', { msg: loadErr })}</p>
  if (!s) return <p className="text-soft">{t('common.loading')}</p>

  const smtp = (patch: Partial<NotifySettings['smtp']>) => setS({ ...s, smtp: { ...s.smtp, ...patch } })
  const email = (patch: Partial<NotifySettings['email']>) => setS({ ...s, email: { ...s.email, ...patch } })
  const hook = (patch: Partial<NotifySettings['webhook']>) => setS({ ...s, webhook: { ...s.webhook, ...patch } })
  const body = (channel?: string) => ({
    ...s,
    smtp: { ...s.smtp, password },
    webhook: { ...s.webhook, secret },
    email: { ...s.email, to: to.split(/[\s,;]+/).filter(Boolean) },
    channel,
  })

  const run = async (what: string, fn: () => Promise<unknown>, ok: string) => {
    setBusy(what)
    setMsg(null)
    try {
      await fn()
      setMsg({ ok: true, text: ok })
    } catch (e) {
      setMsg({ ok: false, text: (e as Error).message })
    } finally {
      setBusy(null)
    }
  }
  const save = () => run('save', async () => load(await api.saveNotify(body())), t('mail.saved'))
  const test = (ch: 'email' | 'webhook') =>
    run(ch, () => api.testNotify(body(ch)), ch === 'email' ? t('mail.testSent', { to }) : t('mail.hookSent'))

  const status = (ch: string) => {
    const st = s.status?.[ch]
    if (!st) return null
    return (
      <span className={`text-[12px] ${st.ok ? 'text-soft' : 'text-danger'}`}>
        {st.ok ? t('mail.lastOk', { date: dateTime(st.at, i18n.language), n: st.count }) : t('mail.lastFail', { date: dateTime(st.at, i18n.language), err: st.error })}
      </span>
    )
  }
  const sevSelect = (id: string, v: string, on: (v: string) => void) => (
    <select id={id} className="input" value={v} onChange={(e) => on(e.target.value)}>
      <option value="critical">{t('alerts.sev.critical')}</option>
      <option value="warning">{t('alerts.atLeastWarning')}</option>
      <option value="info">{t('mail.allAlerts')}</option>
    </select>
  )

  return (
    <>
      <div className="flex flex-col">
        <h1 className="m-0 font-display text-[26px] font-semibold">{t('mail.title')}</h1>
        <span className="text-muted text-[13px]">{t('mail.subtitle')}</span>
      </div>

      <form className="flex flex-col gap-5" onSubmit={(e) => { e.preventDefault(); save() }} noValidate>
        <section className="card p-5 flex flex-col gap-4">
          <h2 className="m-0 text-[15px] font-semibold flex items-center gap-2"><IconMail className="text-accent" /> {t('mail.server')}</h2>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('mail.host')} hint={t('mail.hostHint')}>
              {(id) => <input id={id} className="input" value={s.smtp.host} placeholder="smtp.example.com" autoComplete="off" onChange={(e) => smtp({ host: e.target.value.trim() })} />}
            </Field>
            <div className="grid gap-4 grid-cols-[1fr_120px]">
              <Field label={t('mail.security')}>
                {(id) => (
                  <select id={id} className="input" value={s.smtp.security} onChange={(e) => smtp({ security: e.target.value, port: PORTS[e.target.value] })}>
                    <option value="starttls">STARTTLS</option>
                    <option value="tls">SSL/TLS</option>
                    <option value="none">{t('mail.noEncryption')}</option>
                  </select>
                )}
              </Field>
              <Field label={t('mail.port')}>
                {(id) => <input id={id} className="input" inputMode="numeric" value={s.smtp.port || ''} onChange={(e) => smtp({ port: Number(e.target.value.replace(/\D/g, '')) })} />}
              </Field>
            </div>
            <Field label={t('mail.username')}>
              {(id) => <input id={id} className="input" value={s.smtp.username} autoComplete="off" onChange={(e) => smtp({ username: e.target.value })} />}
            </Field>
            <Field label={t('mail.password')} hint={s.has_password ? t('mail.passwordKept') : undefined}>
              {(id) => <PasswordInput id={id} value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" placeholder={s.has_password ? '••••••••' : ''} />}
            </Field>
            <Field label={t('mail.auth')}>
              {(id) => (
                <select id={id} className="input" value={s.smtp.auth} onChange={(e) => smtp({ auth: e.target.value })}>
                  <option value="auto">{t('mail.authAuto')}</option>
                  <option value="plain">PLAIN</option>
                  <option value="login">LOGIN</option>
                  <option value="cram-md5">CRAM-MD5</option>
                  <option value="none">{t('mail.authNone')}</option>
                </select>
              )}
            </Field>
            <div className="flex items-end">
              <label className="inline-flex items-center gap-2 min-h-11 text-[13px] text-soft cursor-pointer">
                <input type="checkbox" checked={s.smtp.skip_verify} onChange={(e) => smtp({ skip_verify: e.target.checked })} />
                {t('mail.skipVerify')}
              </label>
            </div>
            <Field label={t('mail.from')}>
              {(id) => <input id={id} className="input" type="email" value={s.smtp.from} placeholder="netflow@example.com" onChange={(e) => smtp({ from: e.target.value.trim() })} />}
            </Field>
            <Field label={t('mail.fromName')}>
              {(id) => <input id={id} className="input" value={s.smtp.from_name} onChange={(e) => smtp({ from_name: e.target.value })} />}
            </Field>
          </div>
        </section>

        <section className="card p-5 flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="m-0 text-[15px] font-semibold">{t('mail.alertMails')}</h2>
            <Toggle checked={s.email.enabled} onChange={(v) => email({ enabled: v })} label={s.email.enabled ? t('mail.on') : t('mail.off')} />
          </div>
          <p className="m-0 text-[13px] text-muted">{t('mail.alertMailsHint')}</p>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('mail.to')} hint={t('mail.toHint')} wide>
              {(id) => <input id={id} className="input" value={to} placeholder="admin@example.com" onChange={(e) => setTo(e.target.value)} />}
            </Field>
            <Field label={t('mail.minSeverity')}>{(id) => sevSelect(id, s.email.min_severity, (v) => email({ min_severity: v }))}</Field>
            <Field label={t('mail.language')}>
              {(id) => (
                <select id={id} className="input" value={s.language} onChange={(e) => setS({ ...s, language: e.target.value })}>
                  <option value="en">English</option>
                  <option value="nl">Nederlands</option>
                </select>
              )}
            </Field>
            <Field label={t('mail.baseUrl')} hint={t('mail.baseUrlHint')} wide>
              {(id) => <input id={id} className="input" value={s.base_url} onChange={(e) => setS({ ...s, base_url: e.target.value.trim() })} />}
            </Field>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <button type="button" className="btn" disabled={!!busy || !s.smtp.host} onClick={() => test('email')}>
              {busy === 'email' ? t('mail.sending') : t('mail.sendTest')}
            </button>
            {status('email')}
          </div>
        </section>

        <section className="card p-5 flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="m-0 text-[15px] font-semibold">{t('mail.webhook')}</h2>
            <Toggle checked={s.webhook.enabled} onChange={(v) => hook({ enabled: v })} label={s.webhook.enabled ? t('mail.on') : t('mail.off')} />
          </div>
          <p className="m-0 text-[13px] text-muted">{t('mail.webhookHint')}</p>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="URL" wide>
              {(id) => <input id={id} className="input" value={s.webhook.url} placeholder="https://hooks.slack.com/services/…" onChange={(e) => hook({ url: e.target.value.trim() })} />}
            </Field>
            <Field label={t('mail.format')}>
              {(id) => (
                <select id={id} className="input" value={s.webhook.format} onChange={(e) => hook({ format: e.target.value })}>
                  <option value="json">{t('mail.formatJson')}</option>
                  <option value="slack">Slack / Mattermost</option>
                  <option value="discord">Discord</option>
                </select>
              )}
            </Field>
            <Field label={t('mail.minSeverity')}>{(id) => sevSelect(id, s.webhook.min_severity, (v) => hook({ min_severity: v }))}</Field>
            {s.webhook.format === 'json' && (
              <Field label={t('mail.secret')} hint={s.has_secret ? t('mail.secretKept') : t('mail.secretHint')} wide>
                {(id) => <PasswordInput id={id} value={secret} onChange={(e) => setSecret(e.target.value)} autoComplete="off" placeholder={s.has_secret ? '••••••••' : ''} />}
              </Field>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <button type="button" className="btn" disabled={!!busy || !s.webhook.url} onClick={() => test('webhook')}>
              {busy === 'webhook' ? t('mail.sending') : t('mail.sendHookTest')}
            </button>
            {status('webhook')}
          </div>
        </section>

        {msg && <div className={`alert ${msg.ok ? 'alert-ok' : ''}`} role={msg.ok ? 'status' : 'alert'}>{msg.text}</div>}
        <div className="flex gap-3 sticky bottom-0 py-3 bg-bg border-t border-line">
          <button type="submit" className="btn btn-primary min-w-[160px]" disabled={!!busy}>{busy === 'save' ? t('auth.saving') : t('mail.save')}</button>
        </div>
      </form>
    </>
  )
}
