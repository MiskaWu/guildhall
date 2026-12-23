import type {CaptureErrors, SharingForm} from '../core/capture.ts'
import {isSource, sourceLabels, sourceList} from '../core/sources.ts'
import {SelectField, TextField} from '../ui/index.ts'
import styles from './features.module.css'
import {useSession} from './session.tsx'

const sourceOptions = sourceList.map((s) => ({value: s, label: sourceLabels[s]}))

type Props = {form: SharingForm; onChange: (patch: Partial<SharingForm>) => void; errors: CaptureErrors}

/** 「這是誰、在哪、什麼時候分享的」一句話。上傳檔案與貼連結共用。 */
export function SharingSentence({form, onChange, errors}: Props) {
  return (
    <div className={`${styles.card} ${styles.sentenceCard}`}>
      <div className={styles.sentence}>
        <span>這是</span>
        <TextField label="分享者（選填）" value={form.sharedBy} onChange={(sharedBy) => onChange({sharedBy})} error={errors.sharedBy} placeholder="分享者（不填用你的名字）" size={14} inline />
        <span>在</span>
        <SelectField label="來源" options={sourceOptions} value={form.source} onChange={(v) => onChange({source: isSource(v) ? v : ''})} error={errors.source} required inline />
        <TextField label="頻道或資料夾（選填）" value={form.channel} onChange={(channel) => onChange({channel})} error={errors.channel} placeholder="頻道或資料夾" size={12} inline />
        <span>於</span>
        <TextField label="分享日期" type="date" value={form.sharedOn} onChange={(sharedOn) => onChange({sharedOn})} error={errors.sharedOn} required inline />
        <span>分享的</span>
      </div>
    </div>
  )
}

export function GroupField({form, onChange, errors}: Props) {
  const me = useSession()
  // 畫面顯示群組名稱，送出的是群組 id。
  const options = me.groups.map((g) => ({value: g.id, label: g.name}))
  return (
    <div>
      <SelectField label="誰看得到（群組）" options={options} value={form.group} onChange={(group) => onChange({group})} error={errors.group} required />
      <p className={`${styles.small} ${styles.muted}`}>只有這個群組的成員搜得到、打得開這次收錄。</p>
    </div>
  )
}
