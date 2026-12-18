import {describe, expect, it} from 'vitest'
import {isSource, placeLabel, sourceLabel, sourceList} from './sources.ts'

describe('sources', () => {
  it('契約的四個來源都有中文名稱', () => {
    expect(sourceList.map(sourceLabel)).toEqual(['Discord', 'NAS', '雲端硬碟', '其他'])
  })
  it('只認列舉裡的字，原型上的名字不算', () => {
    expect(isSource('nas')).toBe(true)
    expect(isSource('chat')).toBe(false)
    expect(isSource('toString')).toBe(false)
    expect(isSource(undefined)).toBe(false)
  })
  it('地點：有頻道就帶上，沒有就只寫來源', () => {
    expect(placeLabel('discord', '玩法設計')).toBe('Discord #玩法設計')
    expect(placeLabel('drive', '')).toBe('雲端硬碟')
  })
  it('頻道前面已經有 # 就不再加一個（舊資料、使用者照習慣填的都一樣）', () => {
    expect(placeLabel('discord', '#玩法設計')).toBe('Discord #玩法設計')
    expect(placeLabel('discord', '＃＃ 玩法設計')).toBe('Discord #玩法設計')
    expect(placeLabel('discord', '#')).toBe('Discord')
  })
})
