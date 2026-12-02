import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { ArrowLeft, ArrowUpRight } from 'lucide-react'
import { toast } from 'sonner'
import {
  envPath,
  type Approval,
  type Condition,
  type EnvironmentDetail,
  type TerraformRun,
} from '@/domain/api'
import {
  classQuery,
  environmentQuery,
  mutationRequest,
  type EnvironmentIdentity,
} from '@/domain/queries'
import { formatDate } from '@/lib/format-date'
import { useI18n } from '@/context/language'
import { useSafeMutation } from '@/hooks/use-safe-mutation'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  ApiErrorNotice,
  Code,
  EmptyState,
  Facts,
  Page,
  RouteLoading,
  StatusBadge,
} from '@/components/console'
import { NamedDelete } from '@/components/named-delete'
import { CapacityEditor } from './capacity'
import { detailTabs, type DetailTab } from './detail-tabs'
import { PlanLink } from './plan-link'

export function EnvironmentDetailView({
  identity,
  tab,
  onTab,
}: {
  identity: EnvironmentIdentity
  tab: DetailTab
  onTab: (tab: DetailTab) => void
}) {
  const { t, language } = useI18n()
  const navigate = useNavigate()
  const query = useQuery(environmentQuery(identity))
  const deletion = useSafeMutation(
    (uid: string) => mutationRequest(envPath(identity), 'DELETE', { uid }),
    ['environments', 'classes', 'runs', 'plans']
  )
  const detail = query.data
  const latestPlan = detail?.infrastructureDetail?.latestPlanRun
  const latestPlanRun = detail?.terraformRuns.find(
    (run) => run.name === latestPlan
  )
  return (
    <Page
      title={identity.name}
      description={identity.namespace}
      actions={
        <>
          <Button asChild variant='outline'>
            <Link to='/environments'>
              <ArrowLeft />
              {t('Environments')}
            </Link>
          </Button>
          {detail && (
            <NamedDelete
              name={detail.name}
              uid={detail.uid}
              title={t('Delete environment')}
              description={t(
                'Existing finalizers continue cleanup. Any Terraform Destroy plan requires a separate approval.'
              )}
              disabled={detail.deleting || query.isError}
              pending={deletion.isPending}
              error={deletion.error}
              reset={deletion.reset}
              execute={async (uid) => {
                try {
                  if (!(await deletion.submit(uid))) return false
                  toast.success(t('Deletion requested'))
                  await navigate({ to: '/environments' })
                  return true
                } catch {
                  return false
                }
              }}
            />
          )}
        </>
      }
    >
      {query.isError && (
        <ApiErrorNotice
          error={query.error}
          retry={() => void query.refetch()}
        />
      )}
      {query.isPending && <RouteLoading />}
      {detail && (
        <>
          <div className='mb-4 flex flex-wrap items-center gap-2 text-sm'>
            <StatusBadge
              value={
                detail.deleting
                  ? 'Deleting'
                  : detail.readyStatus === 'Unknown'
                    ? 'Unknown'
                    : detail.phase
              }
            />
            <span className='text-muted-foreground'>
              {t('Generation {{count}}', { count: detail.generation })}
            </span>
            {detail.class && (
              <Button asChild variant='link' className='h-auto px-1'>
                <Link to='/classes/$name' params={{ name: detail.class }}>
                  {detail.class}
                  <ArrowUpRight />
                </Link>
              </Button>
            )}
          </div>
          <Tabs
            value={tab}
            onValueChange={(value) => {
              const selected = detailTabs.find((item) => item.value === value)
              if (selected) onTab(selected.value)
            }}
            className='gap-4'
          >
            <div className='-mx-1 overflow-x-auto p-1'>
              <TabsList aria-label={t('Environment detail sections')}>
                {detailTabs.map((item) => (
                  <TabsTrigger key={item.value} value={item.value}>
                    {t(item.label)}
                  </TabsTrigger>
                ))}
              </TabsList>
            </div>
            <TabsContent value='overview' className='min-w-0 space-y-4'>
              <div className='grid min-w-0 gap-4 xl:grid-cols-2'>
                <FactCard
                  title={t('Environment identity')}
                  values={[
                    [t('Namespace'), detail.namespace],
                    ['UID', <Code>{detail.uid}</Code>],
                    [t('Class'), detail.class],
                    [t('Node count'), detail.nodeCount],
                    [
                      t('Readiness condition'),
                      <StatusBadge value={detail.readyStatus} />,
                    ],
                    [t('Created'), formatDate(detail.createdAt, language)],
                    [
                      t('Updated'),
                      formatDate(detail.lastTransitionTime, language),
                    ],
                  ]}
                />
                <FactCard
                  title={t('Target identity')}
                  values={[
                    [t('Provider'), detail.target.provider],
                    [t('Target cluster'), detail.target.clusterName],
                    [t('Region'), detail.target.region],
                    [t('Account'), detail.target.accountID],
                    [
                      t('Incarnation'),
                      <Code>{detail.target.incarnationID}</Code>,
                    ],
                  ]}
                />
              </div>
              <Conditions conditions={detail.conditions} />
              {detail.class && !detail.deleting && !query.isError && (
                <CapacityEditor detail={detail} />
              )}
            </TabsContent>
            <TabsContent value='infrastructure' className='min-w-0 space-y-4'>
              {detail.infrastructureDetail ? (
                <>
                  <FactCard
                    title={t('Infrastructure')}
                    values={[
                      [t('InfraStack'), detail.infrastructureDetail.name],
                      [
                        t('State'),
                        <StatusBadge
                          value={detail.infrastructureDetail.state}
                        />,
                      ],
                      [
                        t('Desired state'),
                        detail.infrastructureDetail.desiredState,
                      ],
                      [
                        t('Latest plan'),
                        detail.infrastructureDetail.latestPlanRun,
                      ],
                      [
                        t('Last applied run'),
                        detail.infrastructureDetail.lastAppliedRun,
                      ],
                      [
                        t('Convergence evidence'),
                        t(
                          detail.infrastructureDetail.convergenceEvidence
                            ? 'Recorded'
                            : 'Not recorded'
                        ),
                      ],
                    ]}
                  />
                  {detail.infrastructureDetail.condition && (
                    <Conditions
                      conditions={[detail.infrastructureDetail.condition]}
                    />
                  )}
                </>
              ) : (
                <EmptyState title={t('No infrastructure record')} />
              )}
              <Card>
                <CardHeader>
                  <CardTitle>{t('Architecture')}</CardTitle>
                  <CardDescription>
                    {t(
                      'Review the graph and resource changes from the latest immutable Plan.'
                    )}
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {latestPlanRun ? (
                    <PlanLink environment={identity} run={latestPlanRun} />
                  ) : (
                    <p className='text-sm text-muted-foreground'>
                      {t('No current Plan')}
                    </p>
                  )}
                </CardContent>
              </Card>
            </TabsContent>
            <TabsContent value='runs' className='min-w-0'>
              <RunList runs={detail.terraformRuns} environment={identity} />
            </TabsContent>
            <TabsContent value='approvals' className='min-w-0 space-y-4'>
              <Card>
                <CardHeader>
                  <CardTitle>{t('Approval gate')}</CardTitle>
                  <CardDescription>
                    {t(
                      'Approval records the exact Plan binding for controller reconciliation.'
                    )}
                  </CardDescription>
                </CardHeader>
                <CardContent className='flex flex-wrap items-center gap-3'>
                  <StatusBadge value={detail.latestApproval} />
                  {latestPlanRun && (
                    <PlanLink environment={identity} run={latestPlanRun} />
                  )}
                </CardContent>
              </Card>
              <ApprovalList approvals={detail.approvals} />
            </TabsContent>
            <TabsContent value='runtime' className='min-w-0 space-y-4'>
              {detail.runtimeDetail ? (
                <>
                  <FactCard
                    title={t('Runtime reconciliation')}
                    values={[
                      [t('ResourceSet'), detail.runtimeDetail.name],
                      [
                        t('State'),
                        <StatusBadge value={detail.runtimeDetail.state} />,
                      ],
                      [
                        t('Inventoried resources'),
                        detail.runtimeDetail.inventoryItems,
                      ],
                      [
                        t('Inventory limit exceeded'),
                        t(
                          detail.runtimeDetail.inventoryLimitExceeded
                            ? 'Yes'
                            : 'No'
                        ),
                      ],
                      [
                        t('Runtime mutation blocked'),
                        t(detail.runtimeDetail.mutationBlocked ? 'Yes' : 'No'),
                      ],
                      [
                        t('Cleanup evidence'),
                        t(
                          detail.runtimeDetail.cleanupEvidence
                            ? 'Recorded'
                            : 'Not recorded'
                        ),
                      ],
                    ]}
                  />
                  {detail.runtimeDetail.condition && (
                    <Conditions conditions={[detail.runtimeDetail.condition]} />
                  )}
                </>
              ) : (
                <EmptyState title={t('No runtime record')} />
              )}
            </TabsContent>
            <TabsContent value='recovery' className='min-w-0 space-y-4'>
              <Recovery detail={detail} />
            </TabsContent>
            <TabsContent value='applications' className='min-w-0 space-y-4'>
              <Applications detail={detail} />
            </TabsContent>
            <TabsContent value='evidence' className='min-w-0 space-y-4'>
              <Evidence detail={detail} />
            </TabsContent>
            <TabsContent value='timeline' className='min-w-0'>
              <Timeline detail={detail} />
            </TabsContent>
          </Tabs>
        </>
      )}
    </Page>
  )
}

function FactCard({
  title,
  description,
  values,
}: {
  title: string
  description?: string
  values: [string, ReactNode][]
}) {
  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        {description && <CardDescription>{description}</CardDescription>}
      </CardHeader>
      <CardContent>
        <Facts values={values} />
      </CardContent>
    </Card>
  )
}

function Conditions({ conditions }: { conditions: Condition[] }) {
  const { t, language } = useI18n()
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Current conditions')}</CardTitle>
      </CardHeader>
      <CardContent>
        {conditions.length ? (
          <ul className='divide-y'>
            {conditions.map((condition) => (
              <li key={condition.type} className='py-3 first:pt-0 last:pb-0'>
                <div className='flex flex-wrap items-center gap-2 text-sm'>
                  <span className='font-medium'>{t(condition.type)}</span>
                  <StatusBadge value={condition.status} />
                  <span className='text-muted-foreground'>
                    {formatDate(condition.lastTransitionTime, language)}
                  </span>
                </div>
                {condition.reason && (
                  <p className='mt-1 text-sm font-medium [overflow-wrap:anywhere]'>
                    {t(condition.reason)}
                  </p>
                )}
                {condition.message && (
                  <p className='text-sm [overflow-wrap:anywhere] text-muted-foreground'>
                    {t(condition.message)}
                  </p>
                )}
              </li>
            ))}
          </ul>
        ) : (
          <EmptyState title={t('No conditions have been recorded yet.')} />
        )}
      </CardContent>
    </Card>
  )
}

function RunList({
  runs,
  environment,
}: {
  runs: TerraformRun[]
  environment: EnvironmentIdentity
}) {
  const { t, language } = useI18n()
  return runs.length ? (
    <div className='min-w-0 overflow-hidden rounded-md border'>
      <Table>
        <TableHeader>
          <TableRow>
            {[
              'Terraform run',
              'Operation',
              'Outcome',
              'Evidence',
              'Created',
              'Details',
            ].map((label) => (
              <TableHead key={label}>{t(label)}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {[...runs].reverse().map((run) => (
            <TableRow key={run.uid}>
              <TableCell className='font-medium'>{run.name}</TableCell>
              <TableCell>
                {t(run.operation)}
                {run.planMode && ' · ' + t(run.planMode)}
              </TableCell>
              <TableCell>
                <StatusBadge value={run.outcome || run.state} />
              </TableCell>
              <TableCell>
                {t(
                  run.artifactsReady && run.evidenceCaptured
                    ? 'Recorded'
                    : 'Not recorded'
                )}
              </TableCell>
              <TableCell>{formatDate(run.createdAt, language)}</TableCell>
              <TableCell>
                <PlanLink environment={environment} run={run} />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  ) : (
    <EmptyState title={t('No Terraform runs yet')} />
  )
}

function ApprovalList({ approvals }: { approvals: Approval[] }) {
  const { t, language } = useI18n()
  return approvals.length ? (
    <div className='min-w-0 overflow-hidden rounded-md border'>
      <Table>
        <TableHeader>
          <TableRow>
            {[
              'Approval',
              'Terraform run',
              'State',
              'Plan digest',
              'Created',
            ].map((label) => (
              <TableHead key={label}>{t(label)}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {approvals.map((item) => (
            <TableRow key={item.name}>
              <TableCell className='font-medium'>{item.name}</TableCell>
              <TableCell>{item.planRun}</TableCell>
              <TableCell>
                <StatusBadge value={item.state} />
              </TableCell>
              <TableCell className='whitespace-normal'>
                <Code>{item.planDigest}</Code>
              </TableCell>
              <TableCell>{formatDate(item.createdAt, language)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  ) : (
    <EmptyState title={t('No approval records')} />
  )
}

function Recovery({ detail }: { detail: EnvironmentDetail }) {
  const { t } = useI18n()
  const runs = detail.terraformRuns.filter(
    (run) => run.outcome === 'Indeterminate' || run.recoveryOf
  )
  const runtime = detail.runtimeDetail
  return (
    <>
      <FactCard
        title={t('Recovery')}
        description={t(
          'Read-only view of unsettled mutations and recovery evidence.'
        )}
        values={[
          [t('Environment phase'), <StatusBadge value={detail.phase} />],
          [t('Infrastructure'), <StatusBadge value={detail.infrastructure} />],
          [
            t('Runtime mutation fence'),
            t(
              runtime
                ? runtime.mutationBlocked
                  ? 'Blocked'
                  : 'Clear'
                : 'Unknown'
            ),
          ],
          [
            t('Finalizer cleanup'),
            t(detail.deleting ? 'Deletion requested' : 'Not requested'),
          ],
          [
            t('Cleanup evidence'),
            t(runtime?.cleanupEvidence ? 'Recorded' : 'Not recorded'),
          ],
        ]}
      />
      {runs.length ? (
        <div className='grid min-w-0 gap-4 xl:grid-cols-2'>
          {[...runs].reverse().map((run) => (
            <Card className='min-w-0' key={run.uid}>
              <CardHeader>
                <CardTitle className='break-all'>{run.name}</CardTitle>
                <CardDescription>
                  {t(run.operation)} · {t(run.planMode || 'Unknown')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-3'>
                <Facts
                  values={[
                    [
                      t('Result'),
                      <StatusBadge value={run.outcome || run.state} />,
                    ],
                    [
                      t('Linked original run UID'),
                      <Code>{run.recoveryOf}</Code>,
                    ],
                    [
                      t('Approval'),
                      <StatusBadge
                        value={
                          run.approval?.state ||
                          (run.name ===
                          detail.infrastructureDetail?.latestPlanRun
                            ? detail.latestApproval
                            : undefined)
                        }
                      />,
                    ],
                    [
                      t('Evidence'),
                      t(
                        run.artifactsReady && run.evidenceCaptured
                          ? 'Recorded'
                          : 'Not recorded'
                      ),
                    ],
                  ]}
                />
                {run.message && (
                  <p className='text-sm [overflow-wrap:anywhere] text-muted-foreground'>
                    {t(run.message)}
                  </p>
                )}
                <PlanLink environment={detail} run={run} />
              </CardContent>
            </Card>
          ))}
        </div>
      ) : (
        <EmptyState title={t('No recovery-linked runs')} />
      )}
      <Alert>
        <AlertDescription>
          {t(
            'The Console API exposes run references and evidence summaries. Job identity, state lineage and serial remain in controller evidence.'
          )}
        </AlertDescription>
      </Alert>
    </>
  )
}

function Applications({ detail }: { detail: EnvironmentDetail }) {
  const { t } = useI18n()
  const profile = useQuery({
    ...classQuery(detail.class || ''),
    enabled: !!detail.class && !!detail.valkey?.desired,
  })
  const cluster = detail.valkey
  if (!cluster?.desired)
    return <EmptyState title={t('Valkey was not requested')} />
  const runtime = profile.data?.spec.runtimeProfile
  const countObserved = cluster.state === 'Ready' || cluster.state === 'Pending'
  return (
    <>
      <div className='grid min-w-0 gap-4 xl:grid-cols-2'>
        <FactCard
          title={t('Halter Valkey')}
          description={t('Desired topology and reported readiness.')}
          values={[
            [t('State'), <StatusBadge value={cluster.state} />],
            [t('Shards'), cluster.shards],
            [t('Replicas per shard'), cluster.replicas ?? 0],
            [
              t('Ready replicas'),
              countObserved ? (cluster.readyReplicas ?? 0) : undefined,
            ],
            [t('Environment owner UID'), <Code>{detail.uid}</Code>],
            [t('Environment generation'), detail.generation],
          ]}
        />
        <FactCard
          title={t('Class runtime profile')}
          description={t(
            'Storage and image settings from the referenced EnvironmentClass.'
          )}
          values={[
            [t('Storage class'), runtime?.valkeyStorageClass],
            [t('Storage size'), runtime?.valkeyStorageSize],
            [t('Retention policy'), profile.data?.spec.dataRetentionPolicy],
            [t('Halter image'), <Code>{runtime?.operatorImage}</Code>],
            [t('Valkey image'), <Code>{runtime?.valkeyImage}</Code>],
          ]}
        />
      </div>
      {profile.isError && (
        <ApiErrorNotice
          error={profile.error}
          retry={() => void profile.refetch()}
        />
      )}
      <Alert>
        <AlertDescription>
          {t(
            'The Console can configure Valkey during environment creation. The Environment update API changes node count only. Cluster generation, Pods, PVCs and primary roles are outside this read model.'
          )}
        </AlertDescription>
      </Alert>
    </>
  )
}

function Evidence({ detail }: { detail: EnvironmentDetail }) {
  const { t } = useI18n()
  const evidence = detail.evidence
  return (
    <FactCard
      title={t('Latest Terraform evidence')}
      description={t(
        'References and digests from the latest run in this environment.'
      )}
      values={[
        [t('Plan digest'), <Code>{evidence.planDigest}</Code>],
        [t('Plan report'), <Code>{evidence.planReportRef}</Code>],
        [t('Report digest'), <Code>{evidence.planReportDigest}</Code>],
        [t('Terminal result'), <Code>{evidence.terminalResultRef}</Code>],
        [
          t('Terminal result digest'),
          <Code>{evidence.terminalResultDigest}</Code>,
        ],
        [t('Source bundle digest'), <Code>{evidence.sourceBundleDigest}</Code>],
        [
          t('Target discovery digest'),
          <Code>{evidence.targetDiscoveryDigest}</Code>,
        ],
      ]}
    />
  )
}

function Timeline({ detail }: { detail: EnvironmentDetail }) {
  const { t, language } = useI18n()
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Lifecycle timeline')}</CardTitle>
        <CardDescription>{t(detail.timelineNote)}</CardDescription>
      </CardHeader>
      <CardContent>
        {detail.timeline.length ? (
          <ol className='space-y-5 border-s ps-4'>
            {[...detail.timeline].reverse().map((entry, index) => (
              <li
                key={entry.at + entry.resource + index}
                className='relative min-w-0'
              >
                <span className='absolute -start-5 top-1.5 size-2 rounded-full bg-muted-foreground ring-4 ring-card' />
                <div className='flex flex-wrap items-center gap-2'>
                  <span className='text-sm font-medium'>{t(entry.title)}</span>
                  <StatusBadge value={entry.state} />
                  <time
                    dateTime={entry.at}
                    className='text-xs text-muted-foreground'
                  >
                    {formatDate(entry.at, language)}
                  </time>
                </div>
                <p className='text-sm [overflow-wrap:anywhere] text-muted-foreground'>
                  {entry.kind} · {entry.resource}
                </p>
                {entry.message && (
                  <p className='text-sm break-words'>{t(entry.message)}</p>
                )}
              </li>
            ))}
          </ol>
        ) : (
          <EmptyState title={t('No lifecycle evidence yet')} />
        )}
      </CardContent>
    </Card>
  )
}
