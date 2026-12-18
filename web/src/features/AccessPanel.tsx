import {useMutation, useQueryClient} from '@tanstack/react-query'
import {useState} from 'react'
import {ApiError} from '../api/index.ts'
import {docIdPattern} from '../core/docId.ts'
import {Button, TextField} from '../ui/index.ts'
import {useApi} from './apiContext.tsx'
import styles from './features.module.css'

/** 管理者用：整份撤下或恢復一份文件（PUT /api/docs/{id}/access）。撤下後連管理者也看不到。 */
export function AccessPanel() {
  const qc = useQueryClient()
  const api = useApi()
  const [id, setId] = useState('')
  const [message, setMessage] = useState('')
  const valid = docIdPattern.test(id)
  const change = useMutation({
    mutationFn: (allowed: boolean) => api.setAccess(id, allowed),
    onSuccess: (_, allowed) => {
      setMessage(allowed ? '已恢復授權；歷史需要重新確認。' : '已撤下；所有人（包含管理者）都看不到這份文件了。')
      void qc.invalidateQueries({queryKey: ['content']})
    },
    onError: () => setMessage(''),
  })
  const revoke = () => {
    if (window.confirm(`確定要撤下「${id}」？撤下後連管理者也看不到，只能再輸入編號恢復。`)) change.mutate(false)
  }
  return (
    <section className={styles.admin} aria-label="授權管理">
      <h2>授權管理（管理者）</h2>
      <TextField label="文件編號" value={id} onChange={setId} error={id && !valid ? '編號格式不對' : null} />
      <div className={styles.row}>
        <Button disabled={!valid || change.isPending} onClick={revoke}>
          撤下
        </Button>
        <Button disabled={!valid || change.isPending} onClick={() => change.mutate(true)}>
          恢復授權
        </Button>
      </div>
      {change.error ? (
        <p className={styles.alert} role="alert">
          {change.error instanceof ApiError ? change.error.message : '未知的錯誤'}
        </p>
      ) : null}
      {message ? <p role="status">{message}</p> : null}
    </section>
  )
}
