import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowUpRight, Layers3 } from 'lucide-react'
import { toast } from 'sonner'
import type { ClassTemplate } from '@/domain/api'
import { mutationRequest, templatePath, templatesQuery } from '@/domain/queries'
import { release } from '@/domain/release'
import { useI18n } from '@/context/language'
import { useSafeMutation } from '@/hooks/use-safe-mutation'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  ApiErrorNotice,
  EmptyState,
  Page,
  RouteLoading,
} from '@/components/console'
import { NamedDelete } from '@/components/named-delete'

const starters = [
  {
    key: 'release',
    title: 'Published Halter configuration',
    description: 'Release-pinned Runner, Terraform and Halter configuration.',
  },
  {
    key: 'small',
    title: 'Small development',
    description: '1–3 nodes, up to three environments and one concurrent plan.',
  },
  {
    key: 'team',
    title: 'Team development',
    description: '1–10 nodes, up to ten environments and two concurrent plans.',
  },
]

export function Templates() {
  const { t } = useI18n()
  const query = useQuery(templatesQuery())
  return (
    <Page
      title={t('Class templates')}
      description={t(
        'Start from the release configuration or a saved EnvironmentClass template.'
      )}
    >
      <div className='space-y-6'>
        <div className='grid min-w-0 gap-4 lg:grid-cols-3'>
          {starters.map((starter) => (
            <Card key={starter.key} className='min-w-0'>
              <CardHeader>
                <div className='mb-1 flex items-center justify-between'>
                  <Layers3 className='size-4 text-muted-foreground' />
                  <Badge variant='outline'>v{release.version}</Badge>
                </div>
                <CardTitle>{t(starter.title)}</CardTitle>
                <CardDescription>{t(starter.description)}</CardDescription>
              </CardHeader>
              <CardContent>
                <Button asChild variant='outline' size='sm'>
                  <Link
                    to='/classes/new'
                    search={{ template: 'builtin:' + starter.key }}
                  >
                    {t('Use template')}
                    <ArrowUpRight />
                  </Link>
                </Button>
              </CardContent>
            </Card>
          ))}
        </div>
        <section aria-labelledby='saved-templates' className='space-y-3'>
          <h2 id='saved-templates' className='text-lg font-semibold'>
            {t('Saved templates')}
          </h2>
          {query.isError && (
            <ApiErrorNotice
              error={query.error}
              retry={() => void query.refetch()}
            />
          )}
          {query.isPending && <RouteLoading />}
          {query.data &&
            (query.data.length ? (
              <div className='grid min-w-0 gap-4 lg:grid-cols-2 xl:grid-cols-3'>
                {query.data.map((item) => (
                  <SavedTemplate item={item} key={item.uid} />
                ))}
              </div>
            ) : (
              <EmptyState
                title={t('No saved templates')}
                description={t(
                  'Save a template from a validated class configuration or existing class.'
                )}
              />
            ))}
        </section>
      </div>
    </Page>
  )
}

function SavedTemplate({ item }: { item: ClassTemplate }) {
  const { t } = useI18n()
  const remove = useSafeMutation(
    (body: { uid: string; confirmName: string }) =>
      mutationRequest(templatePath(item.name), 'DELETE', body),
    ['templates']
  )
  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle className='[overflow-wrap:anywhere]'>{item.title}</CardTitle>
        <CardDescription className='[overflow-wrap:anywhere]'>
          {item.description || item.name}
        </CardDescription>
      </CardHeader>
      <CardContent className='space-y-3'>
        <p className='text-sm [overflow-wrap:anywhere] text-muted-foreground'>
          {item.spec.version} · {item.spec.target.clusterName}
        </p>
        {item.redacted && (
          <p className='text-sm text-muted-foreground'>
            {t('The API redacted this template. Copying is unavailable.')}
          </p>
        )}
        <div className='flex flex-wrap gap-2'>
          {!item.redacted && (
            <Button variant='outline' asChild>
              <Link to='/classes/new' search={{ template: item.name }}>
                {t('Use template')}
                <ArrowUpRight />
              </Link>
            </Button>
          )}
          <NamedDelete
            name={item.name}
            uid={item.uid}
            title={t('Delete template')}
            description={t('Delete this saved class configuration.')}
            pending={remove.isPending}
            error={remove.error}
            reset={remove.reset}
            execute={async (uid, confirmName) => {
              try {
                if (!(await remove.submit({ uid, confirmName }))) return false
                toast.success(t('Template deleted'))
                return true
              } catch {
                return false
              }
            }}
          />
        </div>
      </CardContent>
    </Card>
  )
}
