import {useBlocker} from '@tanstack/react-router'
import {createContext, useContext, useEffect, useState, type ReactNode} from 'react'

// 「這一頁有沒有還沒送出的內容」的單一出口。離開頁面有三條路，都走路由器的 blocker：
// 站內導覽（連結、取消、上一頁）由 shouldBlockFn 問使用者；關閉分頁與整頁導向（登入、登出）由 enableBeforeUnload 交給瀏覽器的提示。
// Layout 讀 dirty，是為了登入失效時決定要不要自動導去登入。

const Ctx = createContext<{dirty: boolean; setDirty: (v: boolean) => void}>({dirty: false, setDirty: () => {}})

export function UnsavedProvider({children}: {children: ReactNode}) {
  const [dirty, setDirty] = useState(false)
  return <Ctx.Provider value={{dirty, setDirty}}>{children}</Ctx.Provider>
}

export const useHasUnsaved = () => useContext(Ctx).dirty

export const leaveMessage = '這一頁還有沒送出的內容，離開後會消失。確定要離開嗎？'

/** 有未送出的內容時呼叫。離開前會問；沒有內容時完全不攔。 */
export function useUnsavedGuard(dirty: boolean): void {
  const {setDirty} = useContext(Ctx)
  useEffect(() => {
    setDirty(dirty)
    return () => setDirty(false)
  }, [dirty, setDirty])
  useBlocker({
    shouldBlockFn: () => (dirty ? !window.confirm(leaveMessage) : false), // 回傳 true 才是攔下
    enableBeforeUnload: () => dirty,
    disabled: !dirty,
  })
}
