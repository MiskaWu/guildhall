import {getRouteApi} from '@tanstack/react-router'
import {parseTicketId} from '../../core/tracker/ticketId.ts'

const route = getRouteApi('/tracker/$id')

// 空頁，任務 5 來填。
export function TicketPage() {
  const id = parseTicketId(route.useParams().id)
  if (id === null) return <p>找不到這張工單。</p>
  return (
    <section>
      <h1>工單 #{id}</h1>
      <p>這一頁還沒做好。</p>
    </section>
  )
}
