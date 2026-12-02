import { createFileRoute } from '@tanstack/react-router'
import { Classes } from '@/features/classes/list'

export const Route = createFileRoute('/_console/classes/')({
  component: Classes,
})
