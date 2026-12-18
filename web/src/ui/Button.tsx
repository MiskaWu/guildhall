import type {ButtonHTMLAttributes, ReactNode} from 'react'
import styles from './components.module.css'

type Props = ButtonHTMLAttributes<HTMLButtonElement> & {variant?: 'primary' | 'plain'; children: ReactNode}

export function Button({variant = 'plain', className, type = 'button', ...rest}: Props) {
  const cls = [styles.button, variant === 'primary' ? styles.primary : '', className ?? ''].filter(Boolean).join(' ')
  return <button type={type} className={cls} {...rest} />
}
