import {crc32} from 'node:zlib'

/** 最小的 zip（不壓縮）：真伺服器的測試要一份真的 .xlsx 或 .pptx，資料全是合成的，不放二進位檔進版控。 */
export function zip(files: Record<string, string | Buffer>): Buffer {
  const parts: Buffer[] = []
  const index: Buffer[] = []
  let at = 0
  for (const [name, content] of Object.entries(files)) {
    const data = Buffer.from(content as string)
    const common = Buffer.alloc(26) // 版本、旗標、方法、時間都是 0
    common.writeUInt16LE(20, 0)
    common.writeUInt32LE(crc32(data), 10)
    common.writeUInt32LE(data.length, 14)
    common.writeUInt32LE(data.length, 18)
    common.writeUInt16LE(name.length, 22)
    const local = Buffer.concat([Buffer.from('PK\x03\x04', 'latin1'), common, Buffer.from(name), data])
    const tail = Buffer.alloc(14)
    tail.writeUInt32LE(at, 10)
    index.push(Buffer.concat([Buffer.from('PK\x01\x02\x14\x00', 'latin1'), common, tail, Buffer.from(name)]))
    parts.push(local)
    at += local.length
  }
  const central = Buffer.concat(index)
  const end = Buffer.alloc(22)
  end.write('PK\x05\x06', 'latin1')
  end.writeUInt16LE(index.length, 8)
  end.writeUInt16LE(index.length, 10)
  end.writeUInt32LE(central.length, 12)
  end.writeUInt32LE(at, 16)
  return Buffer.concat([...parts, central, end])
}

const ns = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const rel = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const text = (ref: string, value: string, style = 0) => `<c r="${ref}" s="${style}" t="inlineStr"><is><t>${value}</t></is></c>`

const drawingNs = 'http://schemas.openxmlformats.org/drawingml/2006'
/** 蓋住 E2 到 H11 這種範圍，列欄從 0 起算。 */
const over = (row: number, col: number, what: string) =>
  `<xdr:twoCellAnchor><xdr:from><xdr:col>${col}</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>${row}</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:from><xdr:to><xdr:col>${col + 4}</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>${row + 10}</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:to>${what}<xdr:clientData/></xdr:twoCellAnchor>`
const picture = (id: string, alt: string) => `<xdr:pic><xdr:nvPicPr><xdr:cNvPr id="2" name="p" descr="${alt}"/></xdr:nvPicPr><xdr:blipFill><a:blip r:embed="${id}"/></xdr:blipFill></xdr:pic>`
const onePixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')

/** B40 連到這裡。 */
export const linked = 'https://example.invalid/tasks?sheet=2#gid=40'

/** 兩張工作表；「排程」有標題列、底色，字在 B40；A40 的連結是信箱；E2 起一張 PNG、E15 起一個長條圖，另有一張顯示不了的 SVG。 */
export function workbook(marker: string): Buffer {
  return zip({
    'xl/workbook.xml': `<workbook xmlns="${ns}" xmlns:r="${rel}"><sheets><sheet name="說明" sheetId="1" r:id="r1"/><sheet name="排程" sheetId="2" r:id="r2"/></sheets></workbook>`,
    'xl/_rels/workbook.xml.rels': `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="${rel}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="r2" Type="${rel}/worksheet" Target="worksheets/sheet2.xml"/><Relationship Id="r3" Type="${rel}/styles" Target="styles.xml"/></Relationships>`,
    'xl/styles.xml': `<styleSheet xmlns="${ns}"><fonts><font/><font><b/></font></fonts><fills><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FF93C47D"/></patternFill></fill></fills><cellXfs><xf fontId="0" fillId="0"/><xf fontId="1" fillId="0"/><xf fontId="0" fillId="2"/></cellXfs></styleSheet>`,
    'xl/worksheets/sheet1.xml': `<worksheet xmlns="${ns}"><sheetData><row r="1">${text('A1', '這是自動測試產生的試算表')}</row></sheetData></worksheet>`,
    'xl/worksheets/sheet2.xml': `<worksheet xmlns="${ns}" xmlns:r="${rel}"><sheetData><row r="1">${text('A1', '項目', 1)}${text('B1', '內容', 1)}${text('C1', '狀態', 1)}</row><row r="40">${text('A40', '40')}${text('B40', marker)}${text('C40', '完成', 2)}</row></sheetData><hyperlinks><hyperlink r:id="r1" location="gid=40" ref="B40"/><hyperlink r:id="r2" ref="A40"/></hyperlinks><drawing r:id="r3"/></worksheet>`,
    // 試算表軟體把 # 後面的部分另外存。
    'xl/worksheets/_rels/sheet2.xml.rels': `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="${rel}/hyperlink" Target="${linked.split('#')[0]}" TargetMode="External"/><Relationship Id="r2" Type="${rel}/hyperlink" Target="mailto:a@example.invalid" TargetMode="External"/><Relationship Id="r3" Type="${rel}/drawing" Target="../drawings/drawing1.xml"/></Relationships>`,
    'xl/drawings/drawing1.xml': `<xdr:wsDr xmlns:xdr="${drawingNs}/spreadsheetDrawing" xmlns:a="${drawingNs}/main" xmlns:r="${rel}" xmlns:c="${drawingNs}/chart">${over(1, 4, picture('r1', '合成的草圖'))}${over(1, 9, picture('r2', '向量圖'))}${over(14, 4, '<xdr:graphicFrame><xdr:nvGraphicFramePr><xdr:cNvPr id="4" name="c"/></xdr:nvGraphicFramePr><a:graphic><a:graphicData uri="chart"><c:chart r:id="r3"/></a:graphicData></a:graphic></xdr:graphicFrame>')}</xdr:wsDr>`,
    'xl/drawings/_rels/drawing1.xml.rels': `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="${rel}/image" Target="../media/image1.png"/><Relationship Id="r2" Type="${rel}/image" Target="../media/image2.svg"/><Relationship Id="r3" Type="${rel}/chart" Target="../charts/chart1.xml"/></Relationships>`,
    'xl/media/image1.png': onePixel,
    'xl/media/image2.svg': '<svg xmlns="http://www.w3.org/2000/svg"/>',
    'xl/charts/chart1.xml': `<c:chartSpace xmlns:c="${drawingNs}/chart" xmlns:a="${drawingNs}/main"><c:chart><c:plotArea><c:barChart><c:barDir val="col"/><c:ser><c:tx><c:v>合成的銷量</c:v></c:tx><c:cat><c:strLit><c:ptCount val="2"/><c:pt idx="0"><c:v>一月</c:v></c:pt><c:pt idx="1"><c:v>二月</c:v></c:pt></c:strLit></c:cat><c:val><c:numLit><c:ptCount val="2"/><c:pt idx="0"><c:v>12</c:v></c:pt><c:pt idx="1"><c:v>30</c:v></c:pt></c:numLit></c:val></c:ser></c:barChart><c:catAx/><c:valAx/></c:plotArea></c:chart></c:chartSpace>`,
  })
}
