import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowLeft, GitPullRequest } from 'lucide-react'
import { toast } from 'sonner'
import {
  APIError,
  envPath,
  request,
  type Approval,
  type EnvironmentDetail,
  type TerraformRun,
} from '@/domain/api'
import {
  approvalBinding,
  approvalIssue,
  sameBinding,
  type ApprovalBinding,
} from '@/domain/approval'
import {
  environmentQuery,
  mutationRequest,
  planQuery,
  runPath,
  runQuery,
  type EnvironmentIdentity,
} from '@/domain/queries'
import { formatDate } from '@/lib/format-date'
import { useI18n } from '@/context/language'
import { useSafeMutation } from '@/hooks/use-safe-mutation'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ApiErrorNotice,
  Code,
  EmptyState,
  Facts,
  Page,
  RouteLoading,
  StatusBadge,
} from '@/components/console'
import { Topology } from './topology'

const labels: [keyof ApprovalBinding, string][] = [
  ['planRunUID', 'Plan run UID'],
  ['planDigest', 'Plan digest'],
  ['executionContextDigest', 'Execution context digest'],
  ['effectivePlanInputDigest', 'Effective plan input digest'],
  ['planReportRef', 'Plan report'],
  ['planReportDigest', 'Report digest'],
]
type ReviewedPlan = {
  environmentUID: string
  generation: number
  binding: ApprovalBinding
  expires: string
}

export function PlanReview({
  identity,
  runName,
}: {
  identity: EnvironmentIdentity
  runName: string
}) {
  const { t, language } = useI18n()
  const environment = useQuery(environmentQuery(identity))
  const linked = environment.data?.terraformRuns.find(
    (run) => run.name === runName
  )
  const runResult = useQuery({
    ...runQuery(identity.namespace, runName),
    enabled: !!linked,
  })
  const run = runResult.data?.uid === linked?.uid ? runResult.data : undefined
  const graphResult = useQuery({
    ...planQuery(identity.namespace, runName),
    enabled: run?.operation === 'Plan',
  })
  const graphData = graphResult.data
  const graph =
    graphData?.available &&
    graphData.graph?.terraformRunUID === run?.uid &&
    graphData.graph?.planDigest === run?.planDigest
      ? graphData.graph
      : undefined
  const [review, setReview] = useState<ReviewedPlan>()
  const [clock, setClock] = useState(Date.now)
  const current = environment.data
  const issue =
    current && run
      ? approvalIssue(current, run, clock)
      : 'Waiting for complete Plan evidence.'
  const binding = run && approvalBinding(run)
  const errors = environment.isError || runResult.isError

  useEffect(() => {
    const deadline = Date.parse(run?.planExpiresAt || '')
    if (!Number.isFinite(deadline)) return
    const timer = window.setTimeout(
      () => setClock(Date.now()),
      Math.max(0, deadline - Date.now())
    )
    return () => window.clearTimeout(timer)
  }, [run?.planExpiresAt])

  const unchanged =
    !!review &&
    current?.uid === review.environmentUID &&
    current.generation === review.generation &&
    run?.planExpiresAt === review.expires &&
    sameBinding(review.binding, binding)
  const approval = useSafeMutation(
    async (reviewed: ReviewedPlan) => {
      const path = runPath(identity.namespace, runName)
      const [freshEnvironment, freshRun] = await Promise.all([
        request<EnvironmentDetail>(envPath(identity), { cache: 'no-store' }),
        request<TerraformRun>(path, { cache: 'no-store' }),
      ])
      if (
        freshEnvironment.uid !== reviewed.environmentUID ||
        freshEnvironment.generation !== reviewed.generation ||
        freshRun.planExpiresAt !== reviewed.expires ||
        !sameBinding(reviewed.binding, approvalBinding(freshRun))
      ) {
        throw new APIError(
          'StalePlan',
          t('The reviewed Plan changed. Open the latest Plan for a new review.')
        )
      }
      const rejected = approvalIssue(freshEnvironment, freshRun, Date.now())
      if (rejected) throw new APIError('PlanNotApprovable', t(rejected))
      return mutationRequest<Approval>(
        path + '/approve',
        'POST',
        reviewed.binding
      )
    },
    ['environments', 'runs', 'plans']
  )

  return (
    <Page
      title={runName}
      description={identity.namespace + ' / ' + identity.name}
      actions={
        <Button asChild variant='outline'>
          <Link
            to='/environments/$namespace/$name'
            params={identity}
            search={{ tab: 'runs' }}
          >
            <ArrowLeft />
            {t('Terraform runs')}
          </Link>
        </Button>
      }
    >
      {environment.isError && (
        <ApiErrorNotice
          error={environment.error}
          retry={() => void environment.refetch()}
        />
      )}
      {runResult.isError && (
        <ApiErrorNotice
          error={runResult.error}
          retry={() => void runResult.refetch()}
        />
      )}
      {(environment.isPending || (linked && runResult.isPending)) && (
        <RouteLoading />
      )}
      {current && (!linked || (runResult.isSuccess && !run)) && (
        <EmptyState
          title={t('This run is not associated with the current environment.')}
        />
      )}
      {run && current && (
        <div className='space-y-4'>
          <div className='grid min-w-0 items-start gap-4 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]'>
            <Card className='min-w-0'>
              <CardHeader>
                <CardTitle>
                  {t(
                    run.operation === 'Plan' ? 'Plan identity' : 'Run identity'
                  )}
                </CardTitle>
                <CardDescription>
                  {t(run.operation)}
                  {run.planMode && ' · ' + t(run.planMode)}
                </CardDescription>
              </CardHeader>
              <CardContent>
                <Facts
                  values={[
                    [
                      t('Result'),
                      <StatusBadge value={run.outcome || run.state} />,
                    ],
                    [t('Run UID'), <Code>{run.uid}</Code>],
                    ...(run.operation === 'Plan'
                      ? ([
                          [t('Plan digest'), <Code>{run.planDigest}</Code>],
                          [
                            t('Expires'),
                            formatDate(run.planExpiresAt, language),
                          ],
                        ] as [string, React.ReactNode][])
                      : []),
                    [
                      t('Evidence'),
                      t(
                        run.artifactsReady && run.evidenceCaptured
                          ? 'Recorded'
                          : 'Not recorded'
                      ),
                    ],
                    ...(run.recoveryOf
                      ? ([
                          [
                            t('Linked original run UID'),
                            <Code>{run.recoveryOf}</Code>,
                          ],
                        ] as [string, React.ReactNode][])
                      : []),
                  ]}
                />
                {run.operation === 'Plan' && (
                  <details className='mt-3 rounded-md border p-3'>
                    <summary className='cursor-pointer text-sm font-medium'>
                      {t('Execution binding and saved Plan')}
                    </summary>
                    <Facts
                      values={[
                        ...labels
                          .slice(2)
                          .map(([key, label]): [string, React.ReactNode] => [
                            t(label),
                            <Code>
                              {key !== 'planRunUID' ? run[key] : run.uid}
                            </Code>,
                          ]),
                        [t('Saved Plan reference'), <Code>{run.planRef}</Code>],
                      ]}
                    />
                  </details>
                )}
                {run.message && (
                  <p className='mt-3 text-sm [overflow-wrap:anywhere] text-muted-foreground'>
                    {t(run.message)}
                  </p>
                )}
              </CardContent>
            </Card>
            <Card className='min-w-0'>
              <CardHeader>
                <CardTitle>{t('Approval gate')}</CardTitle>
                <CardDescription>
                  {t(
                    'Approval records the exact Plan binding for controller reconciliation.'
                  )}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
                <div>
                  <StatusBadge
                    value={
                      run.approval?.state || (!issue ? 'Required' : 'Unknown')
                    }
                  />
                </div>
                {run.approval && (
                  <p className='text-sm break-all'>{run.approval.name}</p>
                )}
                {issue && (
                  <p className='text-sm text-muted-foreground'>{t(issue)}</p>
                )}
                <Dialog
                  open={!!review}
                  onOpenChange={(open) => {
                    if (approval.isPending) return
                    if (
                      open &&
                      binding &&
                      run.planExpiresAt &&
                      !approvalIssue(current, run, Date.now()) &&
                      !errors
                    ) {
                      approval.reset()
                      setReview({
                        environmentUID: current.uid,
                        generation: current.generation,
                        binding,
                        expires: run.planExpiresAt,
                      })
                    } else setReview(undefined)
                  }}
                >
                  <DialogTrigger asChild>
                    <Button
                      disabled={!!issue || errors || !binding || !current.uid}
                    >
                      <GitPullRequest />
                      {t('Review and approve')}
                    </Button>
                  </DialogTrigger>
                  <DialogContent className='max-h-[90svh] overflow-y-auto sm:max-w-2xl'>
                    <DialogHeader>
                      <DialogTitle>{t('Approve exact plan')}</DialogTitle>
                      <DialogDescription>
                        {t(
                          'Confirm the reviewed binding. The controller determines whether the matching saved Plan can proceed.'
                        )}
                      </DialogDescription>
                    </DialogHeader>
                    {review && (
                      <>
                        <Facts
                          values={[
                            [
                              t('Environment'),
                              identity.namespace + '/' + identity.name,
                            ],
                            [t('Generation'), review.generation],
                            ...labels.map(
                              ([key, label]): [string, React.ReactNode] => [
                                t(label),
                                <Code>{review.binding[key]}</Code>,
                              ]
                            ),
                            [
                              t('Expires'),
                              formatDate(review.expires, language),
                            ],
                          ]}
                        />
                        {!unchanged && (
                          <p role='alert' className='text-sm text-destructive'>
                            {t(
                              'The reviewed Plan changed. Open the latest Plan for a new review.'
                            )}
                          </p>
                        )}
                        {approval.isError && (
                          <ApiErrorNotice error={approval.error} />
                        )}
                        <DialogFooter>
                          <Button
                            variant='outline'
                            disabled={approval.isPending}
                            onClick={() => setReview(undefined)}
                          >
                            {t('Cancel')}
                          </Button>
                          <Button
                            disabled={
                              !unchanged ||
                              !!issue ||
                              errors ||
                              approval.isPending
                            }
                            onClick={async () => {
                              try {
                                const result = await approval.submit(review)
                                if (!result) return
                                toast.success(t('Approval record submitted'))
                                setReview(undefined)
                              } catch {
                                /* Keep the original error and reviewed binding visible. */
                              }
                            }}
                          >
                            {t(
                              approval.isPending
                                ? 'Submitting…'
                                : 'Record approval'
                            )}
                          </Button>
                        </DialogFooter>
                      </>
                    )}
                  </DialogContent>
                </Dialog>
              </CardContent>
            </Card>
          </div>
          {run.operation === 'Plan' && (
            <Card className='min-w-0'>
              <CardHeader>
                <CardTitle>{t('Plan topology')}</CardTitle>
                <CardDescription>
                  {t('Resource changes from the immutable Plan projection.')}
                </CardDescription>
              </CardHeader>
              <CardContent>
                {graphResult.isError ? (
                  <ApiErrorNotice
                    error={graphResult.error}
                    retry={() => void graphResult.refetch()}
                  />
                ) : graphResult.isPending ? (
                  <RouteLoading />
                ) : graph ? (
                  <Topology graph={graph} />
                ) : (
                  <EmptyState
                    title={t('Plan preview unavailable')}
                    description={t(
                      graphData?.available
                        ? 'The graph does not match the current run identity.'
                        : graphData?.message || 'Waiting for Plan evidence'
                    )}
                  />
                )}
              </CardContent>
            </Card>
          )}
        </div>
      )}
    </Page>
  )
}
