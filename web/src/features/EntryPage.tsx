import {Navigate} from '@tanstack/react-router'
import {useSession} from './session.tsx'

/** 進站的網址只帶路：能用 Team Tracker 的人先看到自己的工作，其他人看到文件查詢。 */
export function EntryPage() {
  return <Navigate to={useSession().tracker ? '/tracker' : '/docs'} replace />
}
