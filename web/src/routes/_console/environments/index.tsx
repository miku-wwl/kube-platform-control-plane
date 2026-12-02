import { createFileRoute } from '@tanstack/react-router'
import { Environments } from '@/features/environments'

export const Route = createFileRoute('/_console/environments/')({
  component: Environments,
})
