import { createFileRoute } from '@tanstack/react-router'
import { Templates } from '@/features/classes/templates'

export const Route = createFileRoute('/_console/templates')({
  component: Templates,
})
