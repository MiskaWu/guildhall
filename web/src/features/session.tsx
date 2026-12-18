import {createContext, useContext} from 'react'
import type {Me} from '../api/index.ts'

export const SessionContext = createContext<Me | null>(null)

export function useSession(): Me {
  const me = useContext(SessionContext)
  if (!me) throw new Error('useSession 只能在登入後的畫面內使用')
  return me
}
