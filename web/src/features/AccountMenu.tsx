import {Link} from '@tanstack/react-router'
import {useEffect, useRef} from 'react'
import type {Me} from '../api/index.ts'
import {initialOf} from '../core/people.ts'
import {Avatar, Badge, Button} from '../ui/index.ts'
import styles from './features.module.css'

type Props = {me: Me; switchHref: string; onLogout: () => void; loggingOut: boolean}

/** 帳號選單：頭像與名稱是開關，裡面是所在群組、換帳號、登出。頁首因此不會被這些東西擠成好幾行。 */
export function AccountMenu({me, switchHref, onLogout, loggingOut}: Props) {
  const ref = useRef<HTMLDetailsElement>(null)
  const toggle = useRef<HTMLElement>(null)
  // 點選單外面或按 Escape 就收起來。
  useEffect(() => {
    const close = () => ref.current?.removeAttribute('open')
    const onPointer = (e: PointerEvent) => {
      if (ref.current?.open && e.target instanceof Node && !ref.current.contains(e.target)) close()
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || !ref.current?.open) return
      close()
      toggle.current?.focus() // 焦點原本在選單裡面，收起來之後要回到開關，不能掉到頁面最上面
    }
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer)
      document.removeEventListener('keydown', onKey)
    }
  }, [])
  return (
    <details className={styles.menu} ref={ref}>
      <summary ref={toggle} className={styles.menuSummary} aria-label={`帳號選單：${me.name}`}>
        <Avatar initial={initialOf(me.name)} size={32} />
        <span className={styles.meName}>
          {me.name}
          {me.admin ? '（管理者）' : ''}
        </span>
        <span aria-hidden="true">▾</span>
      </summary>
      <div className={`${styles.card} ${styles.menuPanel}`}>
        {me.groups.length ? (
          <div className={styles.menuGroups}>
            <p className={`${styles.small} ${styles.muted}`}>你所在的群組</p>
            <span className={styles.row}>
              {me.groups.map((g) => (
                <Badge key={g.id}>{g.name}</Badge>
              ))}
            </span>
          </div>
        ) : null}
        {me.discord ? (
          <Link to="/connect/discord" className={styles.textLink} onClick={() => ref.current?.removeAttribute('open')}>
            連結 Discord 帳號
          </Link>
        ) : null}
        <a className={styles.textLink} href={switchHref}>
          換帳號
        </a>
        <Button onClick={onLogout} disabled={loggingOut}>
          登出
        </Button>
      </div>
    </details>
  )
}
