import {useState} from 'react'
import {docIdPattern} from '../core/docId.ts'
import {Button, TextField} from '../ui/index.ts'
import styles from './features.module.css'
import {accessFailure, useSetAccess} from './Withdraw.tsx'

/**
 * 管理者用：照編號撤下或恢復一份文件。平常在文件頁上撤下（Withdraw.tsx）；
 * 撤下後連管理者也打不開那一頁，之後要恢復就靠這裡。
 */
export function AccessPanel() {
  const [id, setId] = useState('')
  const [message, setMessage] = useState('')
  const valid = docIdPattern.test(id)
  const change = useSetAccess(id, (allowed) => setMessage(allowed ? '已恢復授權；歷史需要重新確認。' : '已撤下；所有人（包含管理者）都看不到這份文件了。'))
  const send = (allowed: boolean) => {
    setMessage('')
    change.mutate(allowed)
  }
  const revoke = () => {
    if (window.confirm(`確定要撤下「${id}」？撤下後連管理者也看不到，只能再輸入編號恢復。`)) send(false)
  }
  return (
    <section className={styles.admin} aria-label="授權管理">
      <h2>授權管理（管理者）</h2>
      <TextField label="文件編號" value={id} onChange={setId} error={id && !valid ? '編號格式不對' : null} />
      <div className={styles.row}>
        <Button disabled={!valid || change.isPending} onClick={revoke}>
          撤下
        </Button>
        <Button disabled={!valid || change.isPending} onClick={() => send(true)}>
          恢復授權
        </Button>
      </div>
      {change.error ? (
        <p className={styles.alert} role="alert">
          {accessFailure(change.variables, change.error)}
        </p>
      ) : null}
      {message ? <p role="status">{message}</p> : null}
    </section>
  )
}
