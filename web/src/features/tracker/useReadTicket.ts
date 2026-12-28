// 看過一張單，就把這張單的通知標成已讀（port.go 規則 31）。
import {useMutation, useQueryClient} from '@tanstack/react-query'
import {useEffect} from 'react'
import type {TrackerTicket} from '../../api/index.ts'
import {useApi} from '../apiContext.tsx'
import {useSession} from '../session.tsx'
import {trackerKey} from './queries.ts'

/** 標已讀，之後未讀數、通知面板與首頁重新問。頁首在 SessionContext 外面，所以身分由呼叫的人給。 */
export function useMarkTicketRead(subject: string) {
  const {tracker} = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({id, upTo}: {id: number; upTo: number}) => tracker.readTicket(id, upTo),
    onSettled: () => Promise.all(['me', 'notices', 'home'].map((what) => qc.invalidateQueries({queryKey: trackerKey(subject, what)}))),
  })
}

/** 內頁用：只標到畫面上最新的那件事，讀取之後才發生的還是未讀；畫面更新到更新的事件時再標一次。 */
export function useReadTicket(ticket: TrackerTicket | undefined) {
  const {mutate} = useMarkTicketRead(useSession().subject)
  const id = ticket?.id
  const upTo = ticket?.events.at(-1)?.id
  useEffect(() => {
    if (id && upTo) mutate({id, upTo})
  }, [id, upTo, mutate])
}
