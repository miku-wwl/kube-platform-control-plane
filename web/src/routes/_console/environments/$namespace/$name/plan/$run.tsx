import { createFileRoute } from '@tanstack/react-router'
import { PlanReview } from '@/features/environments/plan'

export const Route = createFileRoute(
  '/_console/environments/$namespace/$name/plan/$run'
)({ component: PlanRoute })
function PlanRoute() {
  const { namespace, name, run } = Route.useParams()
  return (
    <PlanReview
      key={namespace + '/' + name + '/' + run}
      identity={{ namespace, name }}
      runName={run}
    />
  )
}
