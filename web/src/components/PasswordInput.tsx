import { useState, type InputHTMLAttributes } from 'react'
import { useTranslation } from 'react-i18next'
import { IconEye, IconEyeOff } from './Icons'

export function PasswordInput(props: Omit<InputHTMLAttributes<HTMLInputElement>, 'type'>) {
  const { t } = useTranslation()
  const [show, setShow] = useState(false)
  return (
    <div className="relative">
      <input {...props} type={show ? 'text' : 'password'} className="input !pr-12" />
      <button
        type="button"
        className="absolute right-1 top-1/2 -translate-y-1/2 h-10 w-10 grid place-items-center border-0 bg-transparent text-muted hover:text-fg cursor-pointer rounded-lg"
        aria-label={show ? t('auth.hide') : t('auth.show')}
        aria-pressed={show}
        onClick={() => setShow((s) => !s)}
      >
        {show ? <IconEyeOff /> : <IconEye />}
      </button>
    </div>
  )
}
