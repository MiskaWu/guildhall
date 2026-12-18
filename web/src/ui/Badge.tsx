import type {ReactNode} from 'react'
import styles from './components.module.css'

export type BadgeTone = 'plain' | 'strong' | 'ok' | 'bad' | 'warn'
const toneClass: Record<BadgeTone, string> = {plain: '', strong: styles.badgeStrong!, ok: styles.badgeOk!, bad: styles.badgeBad!, warn: styles.badgeWarn!}

export function Badge({tone = 'plain', children}: {tone?: BadgeTone; children: ReactNode}) {
  return <span className={[styles.badge, toneClass[tone]].filter(Boolean).join(' ')}>{children}</span>
}
