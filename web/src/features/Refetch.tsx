import {useMutation, useQueryClient} from '@tanstack/react-query'
import {useRouter} from '@tanstack/react-router'
import type {Refetched} from '../api/index.ts'
import {localToday} from '../core/capture.ts'
import {documentLink} from '../core/target.mts'
import {Button} from '../ui/index.ts'
import {useApi} from './apiContext.tsx'
import styles from './features.module.css'

export type Refetch = ReturnType<typeof useRefetch>

/**
 * 把一份文件的連結再抓一次。抓到新的內容會換到新的那一版，結果要跟著過去，
 * 所以要在版本之上呼叫（見 DocPage），按鈕和結果都從這裡讀。
 */
export function useRefetch(doc: string) {
  const api = useApi()
  const qc = useQueryClient()
  const router = useRouter()
  // 變數是按的時候在看哪一版：不送給伺服器，只用來決定結果顯示在哪一版。
  const send = useMutation<Refetched, Error, number>({
    mutationFn: () => api.refetch(doc, {sharedOn: localToday()}),
    onSettled: () => void qc.invalidateQueries({queryKey: ['content']}), // 失敗也重讀：斷線時不知道伺服器收了沒有
  })
  return {
    busy: send.isPending,
    got: send.data,
    error: send.error,
    /** 結果該顯示在哪一版：抓到新的就是新的那一版，不然是按的時候在看的那一版。 */
    on: send.data?.created ? send.data.version : send.variables,
    run: (from: number) =>
      send.mutate(from, {
        // 取代而不是新增一頁：「回搜尋」才不會先回到上一版。
        onSuccess: ({created, version}) => created && router.history.replace(documentLink({documentId: doc, versionId: String(version)})),
      }),
  }
}

export function RefetchButton({refetch, version}: {refetch: Refetch; version: number}) {
  return (
    // 換到新的那一版時整頁重建，焦點要回到按鈕上。
    <Button disabled={refetch.busy} autoFocus={!!refetch.got?.created && refetch.on === version} onClick={() => refetch.run(version)}>
      {refetch.busy ? '抓取中…' : '重新抓取'}
    </Button>
  )
}

export const hasRefetchNote = ({got, error, on}: Refetch, version: number) => !!(got ?? error) && on === version

export function RefetchNote({refetch, version}: {refetch: Refetch; version: number}) {
  if (!hasRefetchNote(refetch, version)) return null
  const {got, error} = refetch
  if (!got)
    return (
      <p className={styles.alert} role="alert">
        沒有抓到新的內容，這裡的副本還在。{error?.message}
      </p>
    )
  return (
    <p className={`${styles.card} ${styles.refetched}`} role="status">
      {got.created ? `抓到新的內容，收成第 ${got.version} 版。` : `內容和第 ${got.version} 版相同，沒有新增版本。`}
      {got.textOnly ? '原檔太大，只收了文字，沒有圖片。' : ''}
    </p>
  )
}
