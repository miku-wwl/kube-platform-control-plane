import { createFileRoute } from '@tanstack/react-router'
import { ClassDetails } from '@/features/classes/detail'

export const Route = createFileRoute('/_console/classes/$name')({
  component: ClassRoute,
})
function ClassRoute() {
  const { name } = Route.useParams()
  return <ClassDetails key={name} name={name} />
}
