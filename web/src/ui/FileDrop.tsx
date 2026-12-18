import {FileUpload} from '@ark-ui/react/file-upload'
import styles from './components.module.css'

type Props = {label: string; hint?: string; file: File | null; onChange: (file: File | null) => void; error?: string | null}

export function FileDrop({label, hint, file, onChange, error}: Props) {
  return (
    <FileUpload.Root maxFiles={1} onFileChange={(d) => onChange(d.acceptedFiles[0] ?? null)}>
      <FileUpload.Label className={styles.label}>{label}</FileUpload.Label>
      <FileUpload.Dropzone className={styles.dropzone}>
        把檔案拖到這裡，或點一下選檔
        {hint ? <span className={styles.dropHint}>{hint}</span> : null}
        {file ? <div className={styles.fileName}>{file.name}</div> : null}
      </FileUpload.Dropzone>
      <FileUpload.HiddenInput />
      {error ? <span className={styles.error}>{error}</span> : null}
    </FileUpload.Root>
  )
}
