import {useQuery} from '@tanstack/react-query'
import {useApi} from '../apiContext.tsx'
import {contentKey} from '../queries.ts'
import {useSession} from '../session.tsx'

// 兩邊的頁面都會用到的查詢。只有一頁用的，寫在那一頁自己的檔案裡，key 一樣用 trackerKey。

/** 工單查詢的 key：依身分分開，換了人就是另一份快取。 */
export const trackerKey = (subject: string, ...rest: unknown[]) => contentKey(subject, 'tracker', ...rest)

/** 我的角色、能不能管人員、未讀的通知數。 */
export const useTrackerMe = () => {
  const {tracker} = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: trackerKey(subject, 'me'), queryFn: ({signal}) => tracker.me(signal)})
}

/** 類型、狀態，以及我開單時能填與必填的欄位。 */
export const useTrackerFlow = () => {
  const {tracker} = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: trackerKey(subject, 'flow'), queryFn: ({signal}) => tracker.flow(signal)})
}

export const useTrackerPeople = () => {
  const {tracker} = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: trackerKey(subject, 'people'), queryFn: ({signal}) => tracker.people(signal)})
}
