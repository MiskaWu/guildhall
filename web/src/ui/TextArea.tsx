import {Field} from '@ark-ui/react/field'
import type {ReactNode, Ref, TextareaHTMLAttributes} from 'react'
import styles from './components.module.css'

type Props = {
  label: string
  value: string
  onChange: (value: string, input: HTMLTextAreaElement) => void
  hint?: string
  error?: string | null
  ref?: Ref<HTMLTextAreaElement>
  /** 標籤和輸入框之間、輸入框下面，各可以放東西。 */
  above?: ReactNode
  below?: ReactNode
  /** 看不到輸入框，但它還在、還能拿到焦點（例如正在看預覽）。 */
  tucked?: boolean
} & Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, 'value' | 'onChange'>

export function TextArea({label, value, onChange, hint, error, required, disabled, above, below, tucked, ...input}: Props) {
  return (
    <Field.Root className={styles.field} invalid={!!error} required={required} disabled={disabled}>
      <Field.Label className={styles.label}>{label}</Field.Label>
      {above}
      <Field.Textarea
        className={tucked ? 'sr-only' : `${styles.input} ${styles.area}`}
        tabIndex={tucked ? -1 : undefined}
        value={value}
        onChange={(e) => onChange(e.target.value, e.target)}
        {...input}
      />
      {below}
      {hint && !error ? <Field.HelperText className={styles.hint}>{hint}</Field.HelperText> : null}
      {error ? <Field.ErrorText className={styles.error}>{error}</Field.ErrorText> : null}
    </Field.Root>
  )
}
