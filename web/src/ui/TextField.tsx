import {Field} from '@ark-ui/react/field'
import type {InputHTMLAttributes} from 'react'
import styles from './components.module.css'

type Props = {
  label: string
  value: string
  onChange: (value: string) => void
  hint?: string
  error?: string | null
  /** 放在一句話裡的欄位：標籤只給輔助工具讀，寬度自己決定。 */
  inline?: boolean
} & Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'>

export function TextField({label, value, onChange, hint, error, required, inline, ...input}: Props) {
  return (
    <Field.Root className={inline ? `${styles.field} ${styles.inline}` : styles.field} invalid={!!error} required={required}>
      <Field.Label className={inline ? 'sr-only' : styles.label}>{label}</Field.Label>
      <Field.Input className={styles.input} value={value} onChange={(e) => onChange(e.target.value)} {...input} />
      {hint && !error ? <Field.HelperText className={styles.hint}>{hint}</Field.HelperText> : null}
      {error ? <Field.ErrorText className={styles.error}>{error}</Field.ErrorText> : null}
    </Field.Root>
  )
}
