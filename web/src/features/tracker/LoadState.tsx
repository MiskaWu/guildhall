import {Button} from '../../ui/index.ts'
import pages from './pages.module.css'

/** 查詢還沒回來或失敗時的那一塊。 */
export function LoadState({error, retry}: {error: Error | null; retry: () => void}) {
  if (!error) return <p className={pages.muted}>載入中…</p>
  return (
    <div className={pages.alert} role="alert">
      <p>{error.message}</p>
      <Button onClick={retry}>重試</Button>
    </div>
  )
}
