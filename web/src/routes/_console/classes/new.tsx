import { createFileRoute } from '@tanstack/react-router'
import { ClassEditor } from '@/features/classes/editor'

export const Route = createFileRoute('/_console/classes/new')({
  validateSearch: (
    search: Record<string, unknown>
  ): { from?: string; template?: string } => ({
    from:
      typeof search.from === 'string' && search.from ? search.from : undefined,
    template:
      typeof search.template === 'string' && search.template
        ? search.template
        : undefined,
  }),
  component: EditClassRoute,
})
function EditClassRoute() {
  const { from, template } = Route.useSearch()
  return (
    <ClassEditor
      key={from || template || 'release'}
      from={from}
      template={template}
    />
  )
}
