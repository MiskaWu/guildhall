import type {ReactNode} from 'react'
import styles from './components.module.css'

export function Badge({tone = 'plain', children}: {tone?: 'plain' | 'strong' | 'warn'; children: ReactNode}) {
  const cls = [styles.badge, tone === 'strong' ? styles.badgeStrong : '', tone === 'warn' ? styles.badgeWarn : ''].filter(Boolean).join(' ')
  return <span className={cls}>{children}</span>
}
