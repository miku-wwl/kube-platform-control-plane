import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  Activity,
  Boxes,
  CircleCheck,
  GitPullRequest,
  Plus,
} from 'lucide-react'
import {
  Bar,
  BarChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { healthQuery, inventoryQuery } from '@/domain/queries'
import { formatDate } from '@/lib/format-date'
import { useI18n } from '@/context/language'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  ApiErrorNotice,
  EmptyState,
  Page,
  RouteLoading,
  StatusBadge,
} from '@/components/console'

const phaseLabels: Record<string, string> = {
  WaitingApproval: 'Approval',
  RecoveryRequired: 'Recovery',
}

export function Dashboard() {
  const { t, language } = useI18n()
  const inventory = useQuery(inventoryQuery())
  const health = useQuery(healthQuery())
  const environments = inventory.data ?? []
  const ready = environments.filter(
    (item) => item.ready && !item.deleting
  ).length
  const approvals = environments.filter(
    (item) => item.latestApproval === 'Required'
  ).length
  const activeRuns = environments.filter((item) =>
    [
      'Pending',
      'Running',
      'TerraformJobPending',
      'TerraformJobRunning',
    ].includes(
      item.latestTerraformRun?.outcome || item.latestTerraformRun?.reason || ''
    )
  ).length
  const troubled = environments.filter((item) =>
    ['Failed', 'Indeterminate'].includes(item.latestTerraformRun?.outcome || '')
  ).length
  const distribution = new Map<string, number>()
  for (const item of environments) {
    const status = item.deleting
      ? 'Deleting'
      : item.ready
        ? 'Ready'
        : item.phase || 'Unknown'
    distribution.set(status, (distribution.get(status) ?? 0) + 1)
  }
  const chart = Array.from(distribution, ([state, count]) => ({
    name: t(phaseLabels[state] || state),
    count,
  }))
  const recent = [...environments]
    .sort((a, b) =>
      (b.lastTransitionTime || b.createdAt).localeCompare(
        a.lastTransitionTime || a.createdAt
      )
    )
    .slice(0, 5)
  const metrics = [
    {
      title: 'Total environments',
      value: environments.length,
      detail: 'In the current inventory',
      icon: Boxes,
    },
    {
      title: 'Ready environments',
      value: ready,
      detail: 'From the latest readiness condition',
      icon: CircleCheck,
    },
    {
      title: 'Pending approvals',
      value: approvals,
      detail: 'Environments requiring approval',
      icon: GitPullRequest,
    },
    {
      title: 'Active Terraform runs',
      value: activeRuns,
      detail: '{{count}} failed or indeterminate latest runs',
      values: { count: troubled },
      icon: Activity,
    },
  ]
  return (
    <Page
      title={t('Dashboard')}
      overview
      actions={
        <Button asChild className='max-sm:px-2.5'>
          <Link to='/environments/new'>
            <Plus />
            {t('New environment')}
          </Link>
        </Button>
      }
    >
      <Tabs defaultValue='overview' className='gap-4'>
        <TabsList>
          <TabsTrigger value='overview'>{t('Overview')}</TabsTrigger>
          <TabsTrigger value='connection'>{t('API connection')}</TabsTrigger>
        </TabsList>
        <TabsContent value='overview' className='space-y-4'>
          {inventory.isError && (
            <ApiErrorNotice
              error={inventory.error}
              retry={() => void inventory.refetch()}
            />
          )}
          {inventory.isPending && <RouteLoading />}
          {inventory.data && (
            <>
              <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
                {metrics.map(({ title, value, detail, values, icon: Icon }) => (
                  <Card key={title}>
                    <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                      <CardTitle className='text-sm font-medium'>
                        {t(title)}
                      </CardTitle>
                      <Icon
                        className='size-4 shrink-0 text-muted-foreground'
                        aria-hidden='true'
                      />
                    </CardHeader>
                    <CardContent>
                      <div className='text-2xl font-bold'>{value}</div>
                      <p className='text-xs text-muted-foreground'>
                        {t(detail, values)}
                      </p>
                    </CardContent>
                  </Card>
                ))}
              </div>
              <div className='grid gap-4 lg:grid-cols-7'>
                <Card className='min-w-0 lg:col-span-4'>
                  <CardHeader>
                    <CardTitle>{t('Environment health')}</CardTitle>
                    <CardDescription>
                      {t('Current environment counts by phase.')}
                    </CardDescription>
                  </CardHeader>
                  <CardContent>
                    {chart.length ? (
                      <div
                        role='img'
                        aria-label={chart
                          .map(({ name, count }) => name + ' ' + count)
                          .join(', ')}
                        className='h-[350px] min-w-0 text-primary'
                      >
                        <ResponsiveContainer
                          initialDimension={{ width: 360, height: 350 }}
                          width='100%'
                          height='100%'
                        >
                          <BarChart
                            data={chart}
                            margin={{ left: -24, right: 8, top: 8, bottom: 0 }}
                          >
                            <XAxis
                              dataKey='name'
                              axisLine={false}
                              tickLine={false}
                              tickMargin={12}
                              tick={{
                                fill: 'var(--muted-foreground)',
                                fontSize: 12,
                              }}
                            />
                            <YAxis
                              allowDecimals={false}
                              axisLine={false}
                              tickLine={false}
                              tick={{
                                fill: 'var(--muted-foreground)',
                                fontSize: 12,
                              }}
                            />
                            <Tooltip
                              cursor={{ fill: 'var(--muted)' }}
                              contentStyle={{
                                background: 'var(--popover)',
                                color: 'var(--popover-foreground)',
                                borderColor: 'var(--border)',
                              }}
                            />
                            <Bar
                              isAnimationActive={false}
                              name={t('Environments')}
                              dataKey='count'
                              fill='currentColor'
                              radius={[4, 4, 0, 0]}
                              maxBarSize={62}
                            />
                          </BarChart>
                        </ResponsiveContainer>
                      </div>
                    ) : (
                      <EmptyState title={t('No environments')} />
                    )}
                  </CardContent>
                </Card>
                <Card className='min-w-0 lg:col-span-3'>
                  <CardHeader>
                    <CardTitle>{t('Recent activity')}</CardTitle>
                    <CardDescription>
                      {t('Latest transitions in the environment inventory.')}
                    </CardDescription>
                  </CardHeader>
                  <CardContent>
                    {recent.length ? (
                      <ul className='space-y-7'>
                        {recent.map((item) => (
                          <li
                            key={item.uid}
                            className='flex items-center gap-3 sm:gap-4'
                          >
                            <div className='flex size-9 shrink-0 items-center justify-center rounded-full border bg-muted'>
                              <Boxes
                                className='size-4 text-muted-foreground'
                                aria-hidden='true'
                              />
                            </div>
                            <div className='min-w-0 grow'>
                              <Link
                                to='/environments/$namespace/$name'
                                params={item}
                                className='block truncate text-sm font-medium hover:underline'
                              >
                                {item.name}
                              </Link>
                              <p className='truncate text-xs text-muted-foreground'>
                                {item.namespace} ·{' '}
                                {formatDate(
                                  item.lastTransitionTime || item.createdAt,
                                  language
                                )}
                              </p>
                            </div>
                            <div className='max-w-[42%] shrink-0'>
                              <StatusBadge
                                value={
                                  item.latestTerraformRun?.outcome || item.phase
                                }
                              />
                            </div>
                          </li>
                        ))}
                      </ul>
                    ) : (
                      <EmptyState title={t('No recent activity')} />
                    )}
                  </CardContent>
                </Card>
              </div>
            </>
          )}
        </TabsContent>
        <TabsContent value='connection'>
          {health.isError && (
            <ApiErrorNotice
              error={health.error}
              retry={() => void health.refetch()}
            />
          )}
          {health.isPending && <RouteLoading />}
          {health.data && (
            <Card>
              <CardHeader>
                <CardTitle>{t('API connection')}</CardTitle>
              </CardHeader>
              <CardContent className='space-y-2 text-sm'>
                <p>
                  {t('API status')}{' '}
                  <StatusBadge
                    value={
                      health.data.status === 'ok'
                        ? 'Healthy'
                        : health.data.status
                    }
                  />
                </p>
                <p>
                  {t('Advisory provider')} {health.data.aiProvider || '—'}
                </p>
                <p>
                  {t('Artifact preview')}{' '}
                  {t(health.data.artifactPreview ? 'Enabled' : 'Unavailable')}
                </p>
              </CardContent>
            </Card>
          )}
        </TabsContent>
      </Tabs>
    </Page>
  )
}
