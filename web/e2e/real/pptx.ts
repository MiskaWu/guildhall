import {zip} from './xlsx.ts'

const office = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const rels = 'http://schemas.openxmlformats.org/package/2006/relationships'
const ns = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="${office}"`
const slide = (lines: string[], more = '') =>
  `<p:sld ${ns}${more}><p:cSld><p:spTree>${lines.map((l) => `<p:sp><p:txBody><a:p><a:r><a:t>${l}</a:t></a:r></a:p></p:txBody></p:sp>`).join('')}</p:spTree></p:cSld></p:sld>`

/** 三張投影片（合成資料），檔名的號碼故意和放映順序不同；字在第二張，第三張放映時隱藏。 */
export function deck(marker: string): Buffer {
  return zip({
    'ppt/presentation.xml': `<p:presentation ${ns}><p:sldIdLst><p:sldId id="256" r:id="r3"/><p:sldId id="257" r:id="r1"/><p:sldId id="258" r:id="r2"/></p:sldIdLst></p:presentation>`,
    'ppt/_rels/presentation.xml.rels': `<Relationships xmlns="${rels}">${[1, 2, 3].map((n) => `<Relationship Id="r${n}" Type="${office}/slide" Target="slides/slide${n}.xml"/>`).join('')}</Relationships>`,
    'ppt/slides/slide1.xml': slide(['規則', marker]),
    'ppt/slides/slide2.xml': slide(['備用'], ' show="0"'),
    'ppt/slides/slide3.xml': slide(['這是自動測試產生的簡報']),
  })
}
