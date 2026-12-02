import { createFileRoute } from '@tanstack/react-router'
import { EnvironmentDetailView } from '@/features/environments/detail'
import { detailTabs, type DetailTab } from '@/features/environments/detail-tabs'

export const Route = createFileRoute(
  '/_console/environments/$namespace/$name/'
)({
  validateSearch: (search: Record<string, unknown>): { tab?: DetailTab } => ({
    tab: detailTabs.find((item) => item.value === search.tab)?.value,
  }),
  component: DetailRoute,
})

function DetailRoute() {
  const identity = Route.useParams()
  const { tab } = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <EnvironmentDetailView
      key={identity.namespace + '/' + identity.name}
      identity={identity}
      tab={tab ?? 'overview'}
      onTab={(next) =>
        void navigate({
          search: { tab: next === 'overview' ? undefined : next },
          resetScroll: false,
        })
      }
    />
  )
}
