import {Field} from '@ark-ui/react/field'
import type {TextareaHTMLAttributes} from 'react'
import styles from './components.module.css'

type Props = {label: string; value: string; onChange: (value: string) => void; hint?: string; error?: string | null} & Omit<
  TextareaHTMLAttributes<HTMLTextAreaElement>,
  'value' | 'onChange'
>

export function TextArea({label, value, onChange, hint, error, required, disabled, ...input}: Props) {
  return (
    <Field.Root className={styles.field} invalid={!!error} required={required} disabled={disabled}>
      <Field.Label className={styles.label}>{label}</Field.Label>
      <Field.Textarea className={`${styles.input} ${styles.area}`} value={value} onChange={(e) => onChange(e.target.value)} {...input} />
      {hint && !error ? <Field.HelperText className={styles.hint}>{hint}</Field.HelperText> : null}
      {error ? <Field.ErrorText className={styles.error}>{error}</Field.ErrorText> : null}
    </Field.Root>
  )
}
