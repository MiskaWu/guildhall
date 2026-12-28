import {useQuery} from '@tanstack/react-query'
import {Link} from '@tanstack/react-router'
import {longestHow, progressColumns, progressLink, type CountKey, type ProgressRow} from '../../../core/tracker/overview.ts'
import {useApi} from '../../apiContext.tsx'
import {useSession} from '../../session.tsx'
import {LoadState} from '../LoadState.tsx'
import {Tag} from '../parts.tsx'
import {trackerKey} from '../queries.ts'
import styles from './overview.module.css'

/** 期限的兩欄有數字時換成對應的底色；欄名就是旁邊的字。 */
const tones: Partial<Record<CountKey, string>> = {dueSoon: styles.soon, overdue: styles.late}

export function ProgressTab() {
  const {tracker} = useApi()
  const {subject} = useSession()
  const progress = useQuery({queryKey: trackerKey(subject, 'overview', 'people'), queryFn: ({signal}) => tracker.peopleOverview(signal)})
  if (!progress.data) return <LoadState error={progress.error} retry={() => void progress.refetch()} />
  const {people, idle} = progress.data
  return (
    <>
      <p className={styles.lead}>每張沒結案的單只算一次：待驗收的算在驗收人身上，其他算在負責人身上。照姓名排列，數量不代表難度或表現。</p>
      {people.length ? (
        <table className={styles.table} aria-label="人員進度">
          <thead>
            <tr>
              <th scope="col">人員</th>
              {progressColumns.map((c) => (
                <th key={c.key} scope="col">
                  {c.title}
                </th>
              ))}
              <th scope="col">停最久</th>
            </tr>
          </thead>
          <tbody>
            {people.map((row) => (
              <Row key={row.who?.subject ?? ''} row={row} />
            ))}
          </tbody>
        </table>
      ) : (
        <p className={styles.empty}>目前沒有未結案的工單。</p>
      )}
      {idle.length ? <p className={styles.idle}>手上沒有工單：{idle.map((w) => w.name).join('、')}</p> : null}
      <details className={styles.how}>
        <summary>每個數字怎麼算</summary>
        <dl>
          {progressColumns.map((c) => (
            <div key={c.key}>
              <dt>{c.title}</dt>
              <dd>{c.how}</dd>
            </div>
          ))}
          <div>
            <dt>停最久</dt>
            <dd>{longestHow}</dd>
          </div>
        </dl>
        <p>點數字會開清單。清單還不能照驗收人或期限篩選，所以「等他驗收」「快到期」「已逾期」開的是他負責的所有單；「未指定」那一列清單篩不出來，不能點。</p>
      </details>
    </>
  )
}

function Row({row}: {row: ProgressRow}) {
  const name = row.who?.name ?? '未指定'
  return (
    <tr>
      <th scope="row">
        <span className={styles.name}>{name}</span>
        {row.inactive ? <Tag>已停用</Tag> : null}
      </th>
      {progressColumns.map((c) => {
        const value = row[c.key]
        const to = value ? progressLink(row, c.key) : null
        return (
          <td key={c.key} data-label={c.title} className={value ? tones[c.key] : styles.zero}>
            {to ? (
              <Link to="/tracker/list" search={to} className={styles.count} aria-label={`${name}，${c.title} ${value} 張`}>
                {value}
              </Link>
            ) : (
              <span className={styles.count}>{value}</span>
            )}
          </td>
        )
      })}
      <td data-label="停最久" className={styles.longest}>
        <Link to="/tracker/$id" params={{id: String(row.longest.id)}} className={styles.ticket}>
          <span className={styles.ticketTitle}>
            #{row.longest.id} {row.longest.title}
          </span>
          <span className={styles.days}>{row.longest.days} 天</span>
        </Link>
      </td>
    </tr>
  )
}
