import { getRecordResource } from '@/sdk'
import { CONTACT_RECORD_TYPE, type LinkedRecord } from './api'

export function linksWithPage(links: LinkedRecord[]): LinkedRecord[] {
  const rank = (link: LinkedRecord) => (link.record_type === CONTACT_RECORD_TYPE ? 0 : 1)
  return links.filter((link) => getRecordResource(link.record_type)?.detailPath).sort((left, right) => rank(left) - rank(right))
}
