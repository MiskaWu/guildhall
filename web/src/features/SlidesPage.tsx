import {ApiError, type Deck} from '../api/index.ts'
import {documentLink} from '../core/target.mts'
import {SlidesViewer, type Pictures} from '../viewers/SlidesViewer.tsx'
import {usePreview} from './queries.ts'
import {WidePage, type WideProps} from './WidePage.tsx'

const original = '先列出每一張的文字；下載原檔可以看到完整的樣子。'

/** 簡報的文件頁。畫面要等轉檔，所以文字先出來；轉不出來就只有文字。 */
export function SlidesPage({deck, ...page}: WideProps & {deck: Deck}) {
  const {documentId, anchor} = page.target
  const n = page.page.version.n
  const preview = usePreview(documentId, n, deck.preview)
  const gone = preview.error instanceof ApiError && preview.error.status === 404
  const pictures: Pictures = !deck.preview
    ? {state: 'none', why: `這裡沒有簡報的畫面，${original}`}
    : preview.data
      ? {state: 'ready', pdf: preview.data}
      : preview.isFetching
        ? {state: 'loading'}
        : gone
          ? {state: 'none', why: `這份簡報轉不出畫面，${original}`}
          : {state: 'none', why: '畫面還沒準備好，先看文字。', retry: () => void preview.refetch()}
  return (
    <WidePage {...page} compareLabel="兩版並排（比文字）">
      {({aside, close}) => (
        <SlidesViewer
          slides={deck.slides}
          pictures={pictures}
          start={anchor?.kind === 'page' ? anchor.page : undefined}
          linkTo={(slide) => location.origin + documentLink({documentId, versionId: String(n), anchor: {kind: 'page', page: slide}})}
          onPick={close}
          aside={aside}
        />
      )}
    </WidePage>
  )
}
