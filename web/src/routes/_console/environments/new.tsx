import { createFileRoute } from '@tanstack/react-router'
import { EnvironmentBuilder } from '@/features/environments/builder'

export const Route = createFileRoute('/_console/environments/new')({
  validateSearch: (search: Record<string, unknown>): { classRef?: string } => ({
    classRef:
      typeof search.classRef === 'string' && search.classRef
        ? search.classRef
        : undefined,
  }),
  component: EnvironmentBuilderRoute,
})
function EnvironmentBuilderRoute() {
  const { classRef } = Route.useSearch()
  return <EnvironmentBuilder key={classRef || 'default'} classRef={classRef} />
}
