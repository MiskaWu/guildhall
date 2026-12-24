// 期限是日期，大家都用台北時間讀它（internal/tracker/port.go 規則 29），不看各自電腦的時區。

/** 台北的今天，YYYY-MM-DD。 */
export const taipeiToday = (now: Date): string => new Intl.DateTimeFormat('sv-SE', {timeZone: 'Asia/Taipei'}).format(now)

/** 期限過了沒：當天不算過。 */
export const isOverdue = (due: string | null, now: Date): boolean => due !== null && due < taipeiToday(now)
