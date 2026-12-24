// 工單內頁專用：讀單張工單、寫入之後更新快取、草稿、貼上與拖放檔案。
import {useMutation, useQuery, useQueryClient} from '@tanstack/react-query'
import {useEffect, useEffectEvent, useRef, useState} from 'react'
import {ApiError, type TrackerFile, type TrackerTicket} from '../../api/index.ts'
import {readDraft, writeDraft, type Draft} from '../../core/tracker/ticketDraft.ts'
import {fileProblem} from '../../core/tracker/whyNot.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {trackerKey, useTrackerPeople} from './queries.ts'

export const useTicket = (id: number) => {
  const {tracker} = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: trackerKey(subject, 'ticket', id), queryFn: ({signal}) => tracker.ticket(id, signal)})
}

/** 寫入成功之後，把結果放進快取，並讓首頁、清單、通知下次重新問。 */
export function useTicketCache(id: number) {
  const qc = useQueryClient()
  const {subject} = useSession()
  const queryKey = trackerKey(subject, 'ticket', id)
  /** 流程與人員不會因為動了一張單而變。 */
  const stale = (exact: boolean) =>
    qc.invalidateQueries({
      queryKey: trackerKey(subject),
      predicate: ({queryKey: k}) => k[3] !== 'flow' && k[3] !== 'people' && !(exact && k[3] === 'ticket' && k[4] === id),
    })
  return {
    /** 伺服器回了整張單。 */
    async replace(t: TrackerTicket) {
      await qc.cancelQueries({queryKey}) // 送出前就開始的讀取比較舊，不能蓋掉它
      qc.setQueryData(queryKey, t)
      void stale(true)
    },
    /** 只回了一部分（留言、附件）：先放進畫面，再重新讀整張。 */
    async patch(change: (t: TrackerTicket) => TrackerTicket) {
      await qc.cancelQueries({queryKey})
      qc.setQueryData<TrackerTicket>(queryKey, (t) => t && change(t))
      void stale(false)
    },
    /** 被拒絕而且原因是單子變了：重新讀，畫面才對得上。 */
    reread: () => void stale(false),
  }
}

/** 人員代號換成名字；名單還沒讀到時，先用工單上看得到的。 */
export function useNameOf(ticket: TrackerTicket): (subject: string) => string {
  const people = useTrackerPeople()
  return (subject) => people.data?.find((p) => p.subject === subject)?.name ?? [ticket.reporter, ticket.assignee, ticket.reviewer, ticket.sender].find((w) => w?.subject === subject)?.name ?? '另一位'
}

const storage = () => window.localStorage

/** 還沒送出的內容。stored 是有沒有存進瀏覽器；沒存成功時，離開頁面就會不見。 */
export function useDraft(id: number) {
  const {subject} = useSession()
  const [state, setState] = useState(() => ({draft: readDraft(storage, subject, id), stored: true}))
  // 送出是非同步的，回來時要接著最新的內容改，不能用按下當時的那一份。
  const latest = useRef(state.draft)
  const update = (change: (d: Draft) => Draft) => {
    latest.current = change(latest.current)
    setState({draft: latest.current, stored: writeDraft(storage, subject, id, latest.current)})
  }
  return {...state, update}
}

export type Upload = {key: number; file: File; /** 還在傳是 null。 */ error: {message: string; retry: boolean} | null}

/** 上傳附件：一次傳一個，失敗的留在清單上。 */
export function useUploads(id: number, onAdded: (file: TrackerFile) => void) {
  const {tracker} = useApi()
  const cache = useTicketCache(id)
  const [uploads, setUploads] = useState<Upload[]>([])
  const nextKey = useRef(0)
  const send = useMutation({
    scope: {id: `ticket-files-${id}`}, // 同一個 scope 會排隊
    mutationFn: (file: File) => tracker.addFile(id, file),
  })
  const drop = (key: number) => setUploads((all) => all.filter((u) => u.key !== key))
  const start = async ({key, file}: Pick<Upload, 'key' | 'file'>) => {
    try {
      const added = await send.mutateAsync(file)
      drop(key)
      await cache.patch((t) => (t.files.some((f) => f.id === added.id) ? t : {...t, files: [...t.files, added]}))
      onAdded(added)
    } catch (e) {
      const error = {message: e instanceof Error ? e.message : '沒有傳成功', retry: !(e instanceof ApiError) || e.status === 0 || e.status >= 500}
      setUploads((all) => all.map((u) => (u.key === key ? {...u, error} : u)))
      if (e instanceof ApiError && e.status === 403) cache.reread()
    }
  }
  return {
    uploads,
    drop,
    add(files: File[]) {
      // 看得出來不收的先擋：傳到一半被切斷時，看到的會是「連不上」而不是真正的原因。
      const items = files.map((file): Upload => {
        const why = fileProblem(file)
        return {key: nextKey.current++, file, error: why ? {message: why, retry: false} : null}
      })
      setUploads((all) => [...all, ...items])
      for (const item of items) if (!item.error) void start(item)
    },
    retry(u: Upload) {
      setUploads((all) => all.map((x) => (x.key === u.key ? {...x, error: null} : x)))
      void start(u)
    },
  }
}

/** 整頁都可以貼上或拖放檔案。回傳現在是不是正拖著檔案。 */
export function useFileIntake(onFiles: (files: File[]) => void): boolean {
  const [dragging, setDragging] = useState(false)
  const take = useEffectEvent(onFiles)
  useEffect(() => {
    const paste = (e: ClipboardEvent) => {
      const files = [...(e.clipboardData?.files ?? [])]
      if (!files.length) return
      // 從試算表或文件複製時，剪貼簿同時有文字和一張圖；正在打字的人要的是文字。
      const typing = e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLInputElement
      if (typing && e.clipboardData?.getData('text/plain')) return
      e.preventDefault()
      take(files.map(named))
    }
    const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files')
    const over = (e: DragEvent) => {
      if (!hasFiles(e)) return
      e.preventDefault() // 不擋的話，放開時瀏覽器會離開這一頁去開那個檔案
      setDragging(true)
    }
    const leave = (e: DragEvent) => {
      if (!e.relatedTarget) setDragging(false)
    }
    const drop = (e: DragEvent) => {
      setDragging(false)
      if (!hasFiles(e)) return
      e.preventDefault()
      take([...(e.dataTransfer?.files ?? [])])
    }
    document.addEventListener('paste', paste)
    document.addEventListener('dragover', over)
    document.addEventListener('dragleave', leave)
    document.addEventListener('drop', drop)
    return () => {
      document.removeEventListener('paste', paste)
      document.removeEventListener('dragover', over)
      document.removeEventListener('dragleave', leave)
      document.removeEventListener('drop', drop)
    }
  }, [])
  return dragging
}

/** 貼上的截圖每一張都叫 image.png，換成帶時間的名字才分得出來。 */
function named(file: File): File {
  if (!/^image\.\w+$/.test(file.name)) return file
  const time = new Intl.DateTimeFormat('sv-SE', {timeZone: 'Asia/Taipei', dateStyle: 'short', timeStyle: 'medium'}).format(new Date()).replaceAll(':', '')
  return new File([file], file.name.replace('image', `貼上的圖片 ${time}`), {type: file.type})
}
