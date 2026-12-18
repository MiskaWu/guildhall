import {createListCollection, Select} from '@ark-ui/react/select'
import {Portal} from '@ark-ui/react/portal'
import {useMemo} from 'react'
import styles from './components.module.css'

export type Option = {value: string; label: string}

type Props = {
  label: string
  options: readonly Option[]
  value: string
  onChange: (value: string) => void
  /** 給了就多一個「不限」選項，對應空字串。 */
  emptyLabel?: string
  placeholder?: string
  error?: string | null
  required?: boolean
}

const EMPTY = '__empty__'

export function SelectField({label, options, value, onChange, emptyLabel, placeholder, error, required}: Props) {
  const collection = useMemo(() => {
    const items = emptyLabel ? [{value: EMPTY, label: emptyLabel}, ...options] : [...options]
    return createListCollection({items})
  }, [options, emptyLabel])
  const current = value === '' && emptyLabel ? EMPTY : value
  return (
    <Select.Root
      className={styles.field}
      collection={collection}
      value={current ? [current] : []}
      onValueChange={(d) => {
        const v = d.value[0] ?? ''
        onChange(v === EMPTY ? '' : v)
      }}
      invalid={!!error}
      required={required}
    >
      <Select.Label className={styles.label}>{label}</Select.Label>
      <Select.Control>
        <Select.Trigger className={styles.trigger}>
          <Select.ValueText placeholder={placeholder ?? '請選擇'} />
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
      {error ? <span className={styles.error}>{error}</span> : null}
    </Select.Root>
  )
}
