import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { ArrowLeft, Copy, Plus } from 'lucide-react'
import { toast } from 'sonner'
import { classPath, classQuery, mutationRequest } from '@/domain/queries'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  ApiErrorNotice,
  Code,
  CodeBlock,
  Facts,
  Page,
  RouteLoading,
  StatusBadge,
} from '@/components/console'
import { NamedDelete } from '@/components/named-delete'
import { TemplateSave } from './template-save'

export function ClassDetails({ name }: { name: string }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const query = useQuery(classQuery(name))
  const deletion = useSafeMutation(
    (body: { uid: string; confirmName: string }) =>
      mutationRequest(classPath(name), 'DELETE', body),
    ['classes']
  )
  const item = query.data
  return (
    <Page
      title={name}
      description={t('Environment class')}
      actions={
        <>
          <Button variant='outline' asChild>
            <Link to='/classes'>
              <ArrowLeft />
              {t('Classes')}
            </Link>
          </Button>
          {item?.ready && (
            <Button asChild>
              <Link to='/environments/new' search={{ classRef: name }}>
                <Plus />
                {t('Use this class')}
              </Link>
            </Button>
          )}
          {item && !item.redacted && (
            <Button variant='outline' asChild>
              <Link to='/classes/new' search={{ from: name }}>
                <Copy />
                {t('Copy as new version')}
              </Link>
            </Button>
          )}
          {item && (
            <NamedDelete
              name={name}
              uid={item.uid}
              title={t('Delete class')}
              description={t(
                'Existing environments must release this class before deletion.'
              )}
              disabled={item.deleting || item.usageCount > 0 || query.isError}
              pending={deletion.isPending}
              error={deletion.error}
              reset={deletion.reset}
              execute={async (uid, confirmName) => {
                try {
                  if (!(await deletion.submit({ uid, confirmName })))
                    return false
                  toast.success(t('Class deletion requested'))
                  await navigate({ to: '/classes' })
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
      {item && (
        <>
          {item.redacted && (
            <Alert className='mb-4'>
              <AlertDescription>
                {t(
                  'The API redacted this class. Copying and template creation are unavailable.'
                )}
              </AlertDescription>
            </Alert>
          )}
          <Tabs defaultValue='details' className='gap-4'>
            <TabsList>
              <TabsTrigger value='details'>{t('Overview')}</TabsTrigger>
              <TabsTrigger value='yaml'>{t('YAML')}</TabsTrigger>
            </TabsList>
            <TabsContent value='details' className='min-w-0 space-y-4'>
              <div className='grid min-w-0 gap-4 xl:grid-cols-2'>
                <Card className='min-w-0'>
                  <CardHeader>
                    <CardTitle>{t('Class configuration')}</CardTitle>
                  </CardHeader>
                  <CardContent>
                    <Facts
                      values={[
                        [
                          t('State'),
                          <StatusBadge
                            value={
                              item.deleting
                                ? 'Deleting'
                                : item.ready
                                  ? 'Ready'
                                  : 'NotReady'
                            }
                          />,
                        ],
                        [t('Version'), item.version],
                        [t('Environments'), item.usageCount],
                        ['UID', <Code>{item.uid}</Code>],
                        [t('Spec digest'), <Code>{item.specDigest}</Code>],
                        [
                          t('Approval policy'),
                          t(item.spec.approvalPolicy || 'Unknown'),
                        ],
                        [
                          t('Minimum nodes'),
                          item.capacityBounds.minNodeCount ?? 0,
                        ],
                        [
                          t('Maximum nodes'),
                          item.capacityBounds.maxNodeCount || t('Unbounded'),
                        ],
                        [
                          t('Environment limit'),
                          item.capacityBounds.maxEnvironments || t('Unbounded'),
                        ],
                        [
                          t('Concurrent plans'),
                          item.capacityBounds.maxConcurrentPlans ||
                            t('Unbounded'),
                        ],
                        [
                          t('Concurrent applies'),
                          item.capacityBounds.maxConcurrentApplies ||
                            t('Unbounded'),
                        ],
                      ]}
                    />
                  </CardContent>
                </Card>
                <Card className='min-w-0'>
                  <CardHeader>
                    <CardTitle>{t('Target and execution')}</CardTitle>
                  </CardHeader>
                  <CardContent>
                    <Facts
                      values={[
                        [t('Provider'), item.provider],
                        [t('Target cluster'), item.targetCluster],
                        [t('Default region'), item.defaultRegion],
                        [t('Allowed regions'), item.allowedRegions?.join(', ')],
                        [
                          t('Target incarnation UID'),
                          <Code>{item.spec.target.incarnationID}</Code>,
                        ],
                        [
                          t('Pinned source commit'),
                          <Code>{item.spec.source.revision}</Code>,
                        ],
                        [
                          t('Terraform version'),
                          item.spec.executor.terraformVersion,
                        ],
                        [
                          t('Runner image'),
                          <Code>{item.spec.runnerProfile.image}</Code>,
                        ],
                        [
                          t('Runner service account'),
                          item.spec.runnerProfile.serviceAccountName,
                        ],
                        [
                          t('Storage class'),
                          item.spec.runtimeProfile.valkeyStorageClass,
                        ],
                        [
                          t('Storage size'),
                          item.spec.runtimeProfile.valkeyStorageSize,
                        ],
                      ]}
                    />
                  </CardContent>
                </Card>
              </div>
              <Card>
                <CardHeader>
                  <CardTitle>{t('Current conditions')}</CardTitle>
                  <CardDescription>
                    {t(item.readyReason || 'Waiting for controller')}
                  </CardDescription>
                </CardHeader>
                {item.conditions?.length > 0 && (
                  <CardContent className='space-y-2'>
                    {item.conditions.map((condition) => (
                      <div
                        className='text-sm [overflow-wrap:anywhere]'
                        key={condition.type}
                      >
                        <p className='font-medium'>
                          {t(condition.type)}{' '}
                          <StatusBadge value={condition.status} />
                        </p>
                        <p className='text-muted-foreground'>
                          {t(condition.message ?? '')}
                        </p>
                      </div>
                    ))}
                  </CardContent>
                )}
              </Card>
              {!item.redacted && <TemplateSave name={name} spec={item.spec} />}
            </TabsContent>
            <TabsContent value='yaml' className='min-w-0'>
              <CodeBlock label={t('Class YAML')}>{item.yaml}</CodeBlock>
            </TabsContent>
          </Tabs>
        </>
      )}
    </Page>
  )
}
