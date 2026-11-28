import { useTranslation } from 'react-i18next'

export function ComingSoonPage({ feature }: { feature: string }) {
  const { t } = useTranslation()
  const name = t(feature)
  return (
    <>
      <h1 className="m-0 font-display text-[26px] font-semibold">{name}</h1>
      <div className="card p-5">
        <h2 className="m-0 mb-1 text-[15px] font-semibold">{t('soon.title')}</h2>
        <p className="m-0 text-soft">{t('soon.body', { feature: name })}</p>
      </div>
    </>
  )
}
