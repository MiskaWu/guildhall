// 文件編號的格式，與 api/openapi.yaml 的 DocID 一致。
export const docIdPattern = /^[A-Za-z0-9][A-Za-z0-9._~:-]{0,199}$/

export function isDocId(s: string): boolean {
  return docIdPattern.test(s)
}
