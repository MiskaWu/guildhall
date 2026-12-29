import type {Workbook} from '../api/index.ts'
import {documentLink} from '../core/target.mts'
import {SheetViewer} from '../viewers/SheetViewer.tsx'
import {useApi} from './apiContext.tsx'
import {WidePage, type WideProps} from './WidePage.tsx'

/** 試算表的文件頁。 */
export function SheetPage({book, ...page}: WideProps & {book: Workbook}) {
  const api = useApi()
  const {documentId, anchor} = page.target
  const n = page.page.version.n
  const versionId = String(n)
  return (
    <WidePage {...page}>
      {({aside, close}) => (
        <SheetViewer
          book={book}
          start={anchor?.kind === 'cell' ? {sheet: anchor.sheetId, cell: anchor.cell} : undefined}
          linkTo={(sheetId, cell) => location.origin + documentLink({documentId, versionId, anchor: {kind: 'cell', sheetId, cell}})}
          pictureUrl={(i) => api.pictureUrl(documentId, n, i)}
          onPick={close}
          aside={aside}
        />
      )}
    </WidePage>
  )
}
