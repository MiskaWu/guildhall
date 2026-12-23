import {useMutation, useQueryClient} from '@tanstack/react-query'
import {useState, type FormEvent} from 'react'
import {ApiError, type Sharing} from '../api/index.ts'
import {sharerError} from '../core/capture.ts'
import {canCorrectSharer} from '../core/people.ts'
import {Button, Form, TextField} from '../ui/index.ts'
import {useApi} from './apiContext.tsx'
import styles from './features.module.css'
import {useSession} from './session.tsx'

/** 更正這筆分享是誰分享的（例如幫別人上傳時忘了填）。只給收錄的人與管理者；「由誰收錄」不會變。 */
export function SharerEdit({doc, sharing}: {doc: string; sharing: Sharing}) {
  const api = useApi()
  const me = useSession()
  const qc = useQueryClient()
  const [state, setState] = useState<'closed' | 'open' | 'back'>('closed')
  const [name, setName] = useState('')
  const save = useMutation({
    mutationFn: () => api.setSharedBy(doc, sharing.id, name.trim()),
    onSuccess: () => {
      setState('back')
      void qc.invalidateQueries({queryKey: ['content']})
    },
  })
  if (!canCorrectSharer(me, sharing)) return null
  if (state !== 'open')
    return (
      <button
        type="button"
        className={`${styles.textButton} ${styles.tap}`}
        autoFocus={state === 'back'} // 關掉表單後焦點回到原來的按鈕
        aria-label={`改分享者（現在是 ${sharing.sharedBy}）`}
        onClick={() => {
          save.reset()
          setName(sharing.sharedBy)
          setState('open')
        }}
      >
        改分享者
      </button>
    )
  const error = sharerError(name)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!error) save.mutate()
  }
  return (
    <Form className={styles.sharerEdit} onSubmit={submit} noValidate>
      <TextField label="分享者" value={name} onChange={setName} error={error} hint={`收錄者仍然是 ${sharing.recordedBy.name}`} autoFocus />
      {save.error ? (
        <p className={styles.alert} role="alert">
          {save.error instanceof ApiError && save.error.status === 404 ? '這筆分享剛被改過，請重新整理頁面再改。' : `沒有改成：${save.error.message}`}
        </p>
      ) : null}
      <div className={styles.row}>
        <Button type="submit" variant="primary" disabled={!!error || name.trim() === sharing.sharedBy || save.isPending}>
          {save.isPending ? '儲存中…' : '儲存'}
        </Button>
        <Button onClick={() => setState('back')}>取消</Button>
      </div>
    </Form>
  )
}
