import {useRouter} from '@tanstack/react-router'
import type {AnchorHTMLAttributes, ReactNode} from 'react'
import {documentLink, type DocumentTarget} from '../core/target.mts'

type Props = {to: DocumentTarget; children: ReactNode} & Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href'>

/**
 * 文件連結的唯一出口：網址一律由 documentLink 產生，所以畫面上的連結、
 * 「複製固定連結」與直接貼上的網址是同一個形式。
 */
export function DocLink({to, children, onClick, ...rest}: Props) {
  const router = useRouter()
  const href = documentLink(to)
  return (
    <a
      {...rest}
      href={href}
      onClick={(e) => {
        onClick?.(e)
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        router.history.push(href)
      }}
    >
      {children}
    </a>
  )
}
