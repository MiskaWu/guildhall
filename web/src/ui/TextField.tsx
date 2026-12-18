import {Field} from '@ark-ui/react/field'
import type {InputHTMLAttributes} from 'react'
import styles from './components.module.css'

type Props = {
  label: string
  value: string
  onChange: (value: string) => void
  hint?: string
  error?: string | null
} & Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'>

export function TextField({label, value, onChange, hint, error, required, ...input}: Props) {
  return (
    <Field.Root className={styles.field} invalid={!!error} required={required}>
      <Field.Label className={styles.label}>{label}</Field.Label>
      <Field.Input className={styles.input} value={value} onChange={(e) => onChange(e.target.value)} {...input} />
      {hint && !error ? <Field.HelperText className={styles.hint}>{hint}</Field.HelperText> : null}
      {error ? <Field.ErrorText className={styles.error}>{error}</Field.ErrorText> : null}
    </Field.Root>
  )
}
