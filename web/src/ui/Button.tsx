import type {ComponentProps} from 'react'
import styles from './components.module.css'

type Props = ComponentProps<'button'> & {variant?: 'primary' | 'plain'}

export function Button({variant = 'plain', className, type = 'button', ...rest}: Props) {
  const cls = [styles.button, variant === 'primary' ? styles.primary : '', className ?? ''].filter(Boolean).join(' ')
  return <button type={type} className={cls} {...rest} />
}
