import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Retention, type RetentionInfo, type UnifiSettings } from '../api'
import { bytes, count, dateTime } from '../format'
import { Field, Toggle } from '../components/Form'
import { PasswordInput } from '../components/PasswordInput'

/** Settings: for now the UniFi integration that names your devices. */
export function SettingsPage() {
  const { t, i18n } = useTranslation()
  const [s, setS] = useState<UnifiSettings | null>(null)
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState<string | null>(null)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [loadErr, setLoadErr] = useState<string | null>(null)

  const load = (v: UnifiSettings) => {
    setS({ ...v, url: v.url || '' })
    setKey('')
  }
  useEffect(() => {
    api.unifiSettings().then(load).catch((e: Error) => setLoadErr(e.message))
  }, [])
  if (loadErr) return <p className="text-danger">{t('common.error', { msg: loadErr })}</p>
  if (!s) return <p className="text-soft">{t('common.loading')}</p>

  const body = () => ({ enabled: s.enabled, url: s.url, api_key: key, skip_verify: s.skip_verify })
  const run = async (what: string, fn: () => Promise<string>) => {
    setBusy(what)
    setMsg(null)
    try {
      setMsg({ ok: true, text: await fn() })
    } catch (e) {
      setMsg({ ok: false, text: (e as Error).message })
    } finally {
      setBusy(null)
    }
  }
  const test = () => run('test', async () => {
    const st = await api.testUnifi(body())
    return t('settings.unifiOk', { clients: st.clients, devices: st.devices })
  })
  const save = () => run('save', async () => {
    load(await api.saveUnifi(body()))
    return t('mail.saved')
  })
  const st = s.status
  const canTest = !!s.url && (!!key || !!s.has_key)

  return (
    <>
      <div className="flex flex-col">
        <h1 className="m-0 font-display text-[26px] font-semibold">{t('settings.title')}</h1>
        <span className="text-muted text-[13px]">{t('settings.subtitle')}</span>
      </div>
      <form className="flex flex-col gap-5" onSubmit={(e) => { e.preventDefault(); save() }} noValidate>
        <section className="card p-5 flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="m-0 text-[15px] font-semibold">{t('settings.unifi')}</h2>
            <Toggle checked={s.enabled} onChange={(v) => setS({ ...s, enabled: v })} label={s.enabled ? t('mail.on') : t('mail.off')} />
          </div>
          <p className="m-0 text-[13px] text-muted">{t('settings.unifiHint')}</p>
          <ol className="m-0 pl-5 list-decimal text-[13px] text-soft flex flex-col gap-1">
            <li>{t('settings.unifiStep1')}</li>
            <li>{t('settings.unifiStep2')}</li>
            <li>{t('settings.unifiStep3')}</li>
          </ol>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('settings.unifiUrl')} hint={t('settings.unifiUrlHint')}>
              {(id) => <input id={id} className="input" value={s.url} placeholder="https://192.168.1.1" autoComplete="off" onChange={(e) => setS({ ...s, url: e.target.value.trim() })} />}
            </Field>
            <Field label={t('settings.unifiKey')} hint={s.has_key ? t('settings.unifiKeyKept') : undefined}>
              {(id) => <PasswordInput id={id} value={key} onChange={(e) => setKey(e.target.value.trim())} autoComplete="off" placeholder={s.has_key ? '••••••••' : ''} />}
            </Field>
          </div>
          <label className="inline-flex items-center gap-2 min-h-10 text-[13px] text-soft cursor-pointer">
            <input type="checkbox" checked={s.skip_verify} onChange={(e) => setS({ ...s, skip_verify: e.target.checked })} />
            {t('settings.unifiSkipVerify')}
          </label>
          <div className="flex flex-wrap items-center gap-3">
            <button type="button" className="btn" disabled={!!busy || !canTest} onClick={test}>
              {busy === 'test' ? t('settings.testing') : t('settings.testConnection')}
            </button>
            {st && st.at && !st.at.startsWith('0001') && (
              <span className={`text-[12px] ${st.ok ? 'text-soft' : 'text-danger'}`}>
                {st.ok
                  ? t('settings.unifiLast', { date: dateTime(st.at, i18n.language), clients: st.clients, devices: st.devices })
                  : t('mail.lastFail', { date: dateTime(st.at, i18n.language), err: st.error })}
              </span>
            )}
          </div>
        </section>
        {msg && <div className={`alert ${msg.ok ? 'alert-ok' : ''}`} role={msg.ok ? 'status' : 'alert'}>{msg.text}</div>}
        <div className="flex gap-3">
          <button type="submit" className="btn btn-primary min-w-[160px]" disabled={!!busy}>{busy === 'save' ? t('auth.saving') : t('mail.save')}</button>
        </div>
      </form>
      <RetentionSection />
    </>
  )
}

const FIELDS: [keyof Retention, string, number, number][] = [
  ['flows_days', 'ret.flows', 1, 730],
  ['hourly_days', 'ret.hourly', 1, 1830],
  ['minute_days', 'ret.minute', 1, 1830],
  ['alerts_days', 'ret.alerts', 7, 1830],
  ['audit_days', 'ret.audit', 30, 3650],
]

/** How long data is kept, with the size of every table. */
function RetentionSection() {
  const { t, i18n } = useTranslation()
  const lng = i18n.language
  const [info, setInfo] = useState<RetentionInfo | null>(null)
  const [r, setR] = useState<Retention | null>(null)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const load = (v: RetentionInfo) => {
    setInfo(v)
    setR(v.retention)
  }
  useEffect(() => {
    api.retention().then(load).catch((e: Error) => setMsg({ ok: false, text: e.message }))
  }, [])
  const save = async () => {
    if (!r) return
    setBusy(true)
    setMsg(null)
    try {
      load(await api.saveRetention(r))
      setMsg({ ok: true, text: t('ret.saved') })
    } catch (e) {
      setMsg({ ok: false, text: (e as Error).message })
    } finally {
      setBusy(false)
    }
  }
  const usage = (table: string) => info?.tables.find((x) => x.table === table)
  const tableFor: Record<string, string> = { flows_days: 'flows', hourly_days: 'traffic_1h', minute_days: 'traffic_1m', alerts_days: 'alerts', audit_days: 'audit' }
  const used = info?.tables.reduce((a, x) => a + x.bytes, 0) ?? 0

  return (
    <form className="card p-5 flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); save() }} noValidate>
      <h2 className="m-0 text-[15px] font-semibold">{t('ret.title')}</h2>
      <p className="m-0 text-[13px] text-muted">{t('ret.hint')}</p>
      {info && (
        <p className="m-0 text-[13px] text-soft">
          {t('ret.disk', { used: bytes(used), free: bytes(info.disk.free), total: bytes(info.disk.total) })}
        </p>
      )}
      {r && (
        <div className="overflow-x-auto">
          <table className="data min-w-[640px]">
            <thead>
              <tr><th>{t('ret.kind')}</th><th>{t('ret.keep')}</th><th className="num">{t('ret.rows')}</th><th className="num">{t('ret.size')}</th><th>{t('ret.oldest')}</th></tr>
            </thead>
            <tbody>
              {FIELDS.map(([k, label, min, max]) => {
                const u = usage(tableFor[k])
                return (
                  <tr key={k}>
                    <td><span className="flex flex-col"><span>{t(label)}</span><span className="text-[11px] text-muted">{t(`${label}Hint`)}</span></span></td>
                    <td>
                      <span className="inline-flex items-center gap-2">
                        <input className="input !w-[96px] !min-h-9" inputMode="numeric" aria-label={t(label)} value={r[k] || ''}
                          aria-invalid={r[k] < min || r[k] > max}
                          onChange={(e) => setR({ ...r, [k]: Number(e.target.value.replace(/\D/g, '')) })} />
                        <span className="text-[13px] text-soft">{t('ret.days')}</span>
                      </span>
                    </td>
                    <td className="num">{u ? count(u.rows, lng) : '–'}</td>
                    <td className="num">{u ? bytes(u.bytes) : '–'}</td>
                    <td>{u ? dateTime(u.oldest, lng) : '–'}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
      {msg && <div className={`alert ${msg.ok ? 'alert-ok' : ''}`} role={msg.ok ? 'status' : 'alert'}>{msg.text}</div>}
      <div>
        <button type="submit" className="btn btn-primary min-w-[160px]" disabled={busy || !r}>{busy ? t('auth.saving') : t('mail.save')}</button>
      </div>
    </form>
  )
}
