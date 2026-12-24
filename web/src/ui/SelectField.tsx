import {createListCollection, Select} from '@ark-ui/react/select'
import {Portal} from '@ark-ui/react/portal'
import {useId, useMemo} from 'react'
import styles from './components.module.css'

/** disabled 的選項看得到、不能選：原因寫在 label 裡。 */
export type Option = {value: string; label: string; disabled?: boolean}

type Props = {
  label: string
  options: readonly Option[]
  value: string
  onChange: (value: string) => void
  /** 給了就多一個「不限」選項，對應空字串。 */
  emptyLabel?: string
  placeholder?: string
  error?: string | null
  /** 欄位下面的說明。 */
  hint?: string | null
  required?: boolean
  /** 放在一句話裡的欄位：標籤只給輔助工具讀，寬度自己決定。 */
  inline?: boolean
}

const EMPTY = '__empty__'

export function SelectField({label, options, value, onChange, emptyLabel, placeholder, error, hint, required, inline}: Props) {
  const collection = useMemo(() => {
    const items = emptyLabel ? [{value: EMPTY, label: emptyLabel}, ...options] : [...options]
    return createListCollection({items})
  }, [options, emptyLabel])
  const current = value === '' && emptyLabel ? EMPTY : value
  const errorId = useId()
  const hintId = useId()
  return (
    <Select.Root
      className={inline ? `${styles.field} ${styles.inline}` : styles.field}
      collection={collection}
      value={current ? [current] : []}
      onValueChange={(d) => {
        const v = d.value[0] ?? ''
        onChange(v === EMPTY ? '' : v)
      }}
      invalid={!!error}
      required={required}
    >
      <Select.Label className={inline ? 'sr-only' : styles.label}>{label}</Select.Label>
      <Select.Control>
        <Select.Trigger className={styles.trigger} aria-invalid={error ? true : undefined} aria-describedby={[error && errorId, hint && hintId].filter(Boolean).join(' ') || undefined}>
          <Select.ValueText placeholder={placeholder ?? '請選擇'} />
          <span aria-hidden="true">▾</span>
        </Select.Trigger>
      </Select.Control>
      <Portal>
        <Select.Positioner>
          <Select.Content className={styles.content}>
            {collection.items.map((item) => (
              <Select.Item key={item.value} item={item} className={styles.item}>
                <Select.ItemText>{item.label}</Select.ItemText>
                <Select.ItemIndicator>✓</Select.ItemIndicator>
              </Select.Item>
            ))}
          </Select.Content>
        </Select.Positioner>
      </Portal>
      <Select.HiddenSelect />
      {error ? (
        <span id={errorId} className={styles.error}>
          {error}
        </span>
      ) : null}
      {hint ? (
        <span id={hintId} className={styles.hint}>
          {hint}
        </span>
      ) : null}
    </Select.Root>
  )
}
