/** 登入網址。next 只放站內路徑（契約要求 ^/(?!/)）；prompt=login 強制重新輸入帳密，用來換帳號。 */
export function loginUrl(opts: {next?: string; prompt?: 'login'} = {}): string {
  const params = new URLSearchParams()
  if (opts.next && /^\/(?!\/)/.test(opts.next)) params.set('next', opts.next)
  if (opts.prompt) params.set('prompt', opts.prompt)
  const s = params.toString()
  return '/auth/login' + (s ? '?' + s : '')
}
