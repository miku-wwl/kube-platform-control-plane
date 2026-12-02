import { createFileRoute } from '@tanstack/react-router'
import { Settings } from '@/features/settings'

type Section = 'appearance' | 'language' | 'about'

export const Route = createFileRoute('/_console/settings')({
  validateSearch: (query: Record<string, unknown>): { section?: Section } => ({
    section:
      query.section === 'language' || query.section === 'about'
        ? query.section
        : undefined,
  }),
  component: SettingsRoute,
})

function SettingsRoute() {
  const { section } = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <Settings
      section={section ?? 'appearance'}
      onSection={(value) => {
        void navigate({
          search: { section: value === 'appearance' ? undefined : value },
          resetScroll: false,
        })
      }}
    />
  )
}
