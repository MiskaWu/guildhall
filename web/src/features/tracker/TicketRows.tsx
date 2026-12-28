// 清單的工單列，以及首頁也會用到的兩樣東西：蓋住整列的連結、一列的外框。
import {Link} from '@tanstack/react-router'
import type {ReactNode} from 'react'
import type {TrackerRow} from '../../api/index.ts'
import {priorityLabels} from '../../core/tracker/labels.ts'
import {isLate} from '../../core/tracker/lists.ts'
import type {ListQuery} from '../../core/tracker/listQuery.ts'
import {directionOf, nextSort, sortColumns, sortHint} from '../../core/tracker/listTools.ts'
import {KindTag, PersonName, RankBadge, ReasonTags, StateBadge} from './parts.tsx'
import styles from './TicketRows.module.css'

type Sort = NonNullable<ListQuery['sort']>

/** 一列的外框：色條平常看得出是哪一種單，過期的單換成紅色並加粗。過期另外有標籤寫出來，不只靠顏色。 */
export function rowFrame(t: TrackerRow, now: Date, columns: string | undefined) {
  const late = isLate(t, now)
  return {className: [styles.row, late ? styles.rowLate : '', columns].filter(Boolean).join(' '), style: {borderLeftColor: late ? 'var(--color-danger)' : `var(--kind-${t.kind}-bar)`}}
}

/** 整列都點得到，但對鍵盤與輔助工具只有這一個連結。外層要是 .row。 */
export function TicketLink({row}: {row: Pick<TrackerRow, 'id' | 'title'>}) {
  return (
    <Link to="/tracker/$id" params={{id: String(row.id)}} className={styles.link}>
      <span className={styles.number}>#{row.id}</span> {row.title}
    </Link>
  )
}

/** 欄名：電腦上寫在表頭，這裡只給輔助工具讀；手機上沒有表頭，就寫在值的前面。 */
function Cell({name, children}: {name: string; children: ReactNode}) {
  return (
    <span className={styles.cell}>
      <span className={styles.name}>{name}</span>
      {children}
    </span>
  )
}

const arrows = {up: '↑', down: '↓', none: '↕'}

/** 欄位標題就是排序的按鈕。欄名在每一列自己有寫，這一排對輔助工具來說是「排序」。 */
function SortHead({sort, onSort}: {sort: Sort | undefined; onSort: (sort: Sort | '') => void}) {
  return (
    <div className={`${styles.columns} ${styles.head}`} role="group" aria-label="排序">
      {sortColumns.map((c) => {
        const now = directionOf(sort, c.key)
        return (
          <button key={c.key} type="button" className={now ? `${styles.sort} ${styles.sorted}` : styles.sort} aria-label={sortHint(c, sort)} title={sortHint(c, sort)} onClick={() => onSort(nextSort(sort, c.key))}>
            {c.title} <span aria-hidden="true">{arrows[now ?? 'none']}</span>
          </button>
        )
      })}
    </div>
  )
}

export function TicketRows({rows, label, sort, onSort}: {rows: readonly TrackerRow[]; label: string; sort: Sort | undefined; onSort: (sort: Sort | '') => void}) {
  const now = new Date()
  return (
    <div className={styles.card}>
      <SortHead sort={sort} onSort={onSort} />
      <ul className={styles.rows} aria-label={label}>
        {rows.map((t) => (
          <li key={t.id} {...rowFrame(t, now, styles.columns)}>
            <span className={styles.kind}>
              <KindTag kind={t.kind} />
            </span>
            <span className={styles.title}>
              <RankBadge rank={t.rank} />
              <TicketLink row={t} />
            </span>
            <span className={styles.state}>
              <StateBadge state={t.state} />
            </span>
            <Cell name="負責人">
              <PersonName who={t.assignee} />
            </Cell>
            <Cell name="驗收人">
              <PersonName who={t.reviewer} />
            </Cell>
            <Cell name="優先順序">
              {t.priority ? <span className={t.priority === 'high' ? styles.high : undefined}>{priorityLabels[t.priority as keyof typeof priorityLabels]}</span> : <span className={styles.none}>未定</span>}
            </Cell>
            <Cell name="期限">
              <span className={t.due ? styles.date : styles.none}>{t.due ?? '沒有期限'}</span>
              {/* 這一欄只說期限的事；等級與優先順序各有自己的位置。 */}
              <ReasonTags row={{...t, rank: '', priority: ''}} />
            </Cell>
          </li>
        ))}
      </ul>
    </div>
  )
}
