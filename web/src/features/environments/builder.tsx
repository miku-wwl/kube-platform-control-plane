import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { FileCode, Sparkles } from 'lucide-react'
import { toast } from 'sonner'
import { stringify } from 'yaml'
import type {
  DraftRequest,
  DraftResponse,
  EnvironmentDetail,
} from '@/domain/api'
import {
  draftFields,
  emptyEnvironment,
  environmentSchema,
  nodeError,
  toEnvironmentPayload,
  type EnvironmentInput,
  type EnvironmentPayload,
} from '@/domain/environment-input'
import { classesQuery, healthQuery, mutationRequest } from '@/domain/queries'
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
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import {
  ApiErrorNotice,
  CodeBlock,
  Facts,
  Page,
  RouteLoading,
} from '@/components/console'

export function EnvironmentBuilder({ classRef }: { classRef?: string }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const classes = useQuery(classesQuery())
  const health = useQuery(healthQuery())
  const list = classes.data ?? []
  const schema = environmentSchema(list)
  const form = useForm<EnvironmentInput>({
    resolver: zodResolver(schema),
    defaultValues: { ...emptyEnvironment, classRef: classRef || '' },
    mode: 'onChange',
  })
  const values = { ...emptyEnvironment, ...useWatch({ control: form.control }) }
  const selected = list.find((item) => item.name === values.classRef)
  const [tab, setTab] = useState('manual')
  const [description, setDescription] = useState('')
  const [draft, setDraft] = useState<{
    input: DraftRequest
    output: DraftResponse
  }>()
  const [showPreview, setShowPreview] = useState(false)
  const create = useSafeMutation(
    (body: EnvironmentPayload) =>
      mutationRequest<
        Pick<EnvironmentDetail, 'name' | 'namespace' | 'uid' | 'generation'>
      >('/api/environments', 'POST', body),
    ['environments', 'classes']
  )
  const generation = useSafeMutation((body: DraftRequest) =>
    mutationRequest<DraftResponse>('/api/drafts', 'POST', body)
  )
  const bytes = new TextEncoder().encode(description).length
  const draftInput: DraftRequest = {
    description,
    name: values.name || undefined,
    namespace: values.namespace,
    classRef: values.classRef,
    region: values.region || undefined,
    nodeCount: nodeError(values.nodeCount)
      ? undefined
      : Number(values.nodeCount),
  }
  const currentDraft =
    draft && JSON.stringify(draft.input) === JSON.stringify(draftInput)
      ? draft.output
      : undefined
  const parsed = schema.safeParse(values)
  const payload = parsed.success ? toEnvironmentPayload(parsed.data) : undefined
  const preview =
    payload &&
    stringify({
      apiVersion: 'platform.example.io/v1alpha1',
      kind: 'PlatformEnvironment',
      metadata: { name: payload.name, namespace: payload.namespace },
      spec: {
        classRef: { name: payload.classRef },
        region: payload.region || selected?.defaultRegion || undefined,
        capacity: { nodeCount: payload.nodeCount },
        valkey: {
          enabled: payload.valkeyEnabled,
          shards: payload.valkeyShards,
          replicas: payload.valkeyReplicas,
        },
        desiredState: 'Present',
      },
    })

  async function submit(input: EnvironmentInput) {
    try {
      const result = await create.submit(toEnvironmentPayload(input))
      if (!result) return
      toast.success(t('Environment submitted'))
      await navigate({
        to: '/environments/$namespace/$name',
        params: { namespace: result.namespace, name: result.name },
      })
    } catch {
      // Keep the form and the backend diagnostic visible for review.
    }
  }

  async function generate() {
    setDraft(undefined)
    try {
      const output = await generation.submit(draftInput)
      if (output) setDraft({ input: draftInput, output })
    } catch {
      // The advisory API error is shown beside the request.
    }
  }

  function input(
    name: Exclude<keyof EnvironmentInput, 'valkeyEnabled' | 'classRef'>,
    label: string,
    numeric = false
  ) {
    return (
      <FormField
        control={form.control}
        name={name}
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t(label)}</FormLabel>
            <FormControl>
              <Input
                inputMode={numeric ? 'numeric' : 'text'}
                autoComplete='off'
                {...field}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
    )
  }

  return (
    <Page
      title={t('Environment Builder')}
      description={t(
        'Configure a class-based environment for the control plane to reconcile.'
      )}
      actions={
        <Button asChild variant='outline'>
          <Link to='/environments'>{t('Environments')}</Link>
        </Button>
      }
    >
      {classes.isError && (
        <ApiErrorNotice
          error={classes.error}
          retry={() => void classes.refetch()}
        />
      )}
      {classes.isPending && <RouteLoading />}
      {classes.data && (
        <>
          {!list.some((item) => item.ready && !item.deleting) && (
            <Alert className='mb-4'>
              <AlertDescription>
                {t('A Ready EnvironmentClass is required.')}{' '}
                <Link to='/classes' className='font-medium underline'>
                  {t('Classes')}
                </Link>
              </AlertDescription>
            </Alert>
          )}
          <Tabs value={tab} onValueChange={setTab} className='gap-5'>
            <TabsList>
              <TabsTrigger value='manual'>
                {t('Manual configuration')}
              </TabsTrigger>
              <TabsTrigger value='advisory'>
                <Sparkles />
                {t('AI draft')}
              </TabsTrigger>
            </TabsList>
            <div className='grid min-w-0 items-start gap-6 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]'>
              <TabsContent value='manual' className='min-w-0'>
                <Card>
                  <CardHeader>
                    <CardTitle>{t('Environment configuration')}</CardTitle>
                    <CardDescription>
                      {t('Choose a Ready class and an existing namespace.')}
                    </CardDescription>
                  </CardHeader>
                  <CardContent>
                    <Form {...form}>
                      <form
                        noValidate
                        onSubmit={form.handleSubmit(submit)}
                        className='space-y-5'
                      >
                        <fieldset
                          disabled={create.isPending}
                          className='min-w-0 space-y-5'
                        >
                          <div className='grid gap-4 sm:grid-cols-2'>
                            {input('name', 'Environment name')}
                            {input('namespace', 'Namespace')}
                          </div>
                          <FormField
                            control={form.control}
                            name='classRef'
                            render={({ field }) => (
                              <FormItem>
                                <FormLabel>{t('Environment class')}</FormLabel>
                                <Select
                                  value={field.value}
                                  disabled={create.isPending}
                                  onValueChange={(name) => {
                                    field.onChange(name)
                                    form.setValue('region', '', {
                                      shouldValidate:
                                        form.formState.isSubmitted,
                                    })
                                  }}
                                >
                                  <FormControl>
                                    <SelectTrigger
                                      ref={field.ref}
                                      className='w-full'
                                    >
                                      <SelectValue
                                        placeholder={t('Select a class')}
                                      />
                                    </SelectTrigger>
                                  </FormControl>
                                  <SelectContent>
                                    {list.map((item) => (
                                      <SelectItem
                                        key={item.name}
                                        value={item.name}
                                        disabled={!item.ready || item.deleting}
                                      >
                                        {item.name} ·{' '}
                                        {t(
                                          item.ready ? 'Ready' : 'Unavailable'
                                        )}
                                      </SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                                <FormMessage />
                              </FormItem>
                            )}
                          />
                          <div className='grid gap-4 sm:grid-cols-2'>
                            {selected?.allowedRegions?.length ? (
                              <FormField
                                control={form.control}
                                name='region'
                                render={({ field }) => (
                                  <FormItem>
                                    <FormLabel>{t('Region')}</FormLabel>
                                    <Select
                                      value={
                                        field.value ||
                                        selected.defaultRegion ||
                                        ''
                                      }
                                      disabled={create.isPending}
                                      onValueChange={field.onChange}
                                    >
                                      <FormControl>
                                        <SelectTrigger
                                          ref={field.ref}
                                          className='w-full'
                                        >
                                          <SelectValue
                                            placeholder={t('Select a region')}
                                          />
                                        </SelectTrigger>
                                      </FormControl>
                                      <SelectContent>
                                        {selected.allowedRegions?.map(
                                          (region) => (
                                            <SelectItem
                                              key={region}
                                              value={region}
                                            >
                                              {region}
                                            </SelectItem>
                                          )
                                        )}
                                      </SelectContent>
                                    </Select>
                                    <FormMessage />
                                  </FormItem>
                                )}
                              />
                            ) : (
                              input('region', 'Region')
                            )}
                            {input('nodeCount', 'Node count', true)}
                          </div>
                          <Separator />
                          <FormField
                            control={form.control}
                            name='valkeyEnabled'
                            render={({ field }) => (
                              <FormItem className='flex items-start justify-between gap-4'>
                                <div className='space-y-1'>
                                  <FormLabel>{t('Enable Valkey')}</FormLabel>
                                  <FormDescription>
                                    {t(
                                      'Request a Halter-managed Valkey cluster at creation.'
                                    )}
                                  </FormDescription>
                                </div>
                                <FormControl>
                                  <Switch
                                    disabled={create.isPending}
                                    checked={field.value}
                                    onCheckedChange={field.onChange}
                                  />
                                </FormControl>
                              </FormItem>
                            )}
                          />
                          {values.valkeyEnabled && (
                            <div className='grid gap-4 sm:grid-cols-2'>
                              {input('valkeyShards', 'Shards', true)}
                              {input(
                                'valkeyReplicas',
                                'Replicas per shard',
                                true
                              )}
                            </div>
                          )}
                        </fieldset>
                        {create.isError && (
                          <ApiErrorNotice error={create.error} />
                        )}
                        <div className='flex flex-wrap gap-2'>
                          <Button type='submit' disabled={create.isPending}>
                            {t(
                              create.isPending
                                ? 'Submitting…'
                                : 'Create environment'
                            )}
                          </Button>
                          <Button
                            type='button'
                            variant='outline'
                            aria-expanded={showPreview}
                            onClick={() => setShowPreview((open) => !open)}
                          >
                            <FileCode />
                            {t('YAML preview')}
                          </Button>
                        </div>
                        {showPreview &&
                          (preview ? (
                            <CodeBlock label={t('YAML preview')}>
                              {preview}
                            </CodeBlock>
                          ) : (
                            <p className='text-sm text-muted-foreground'>
                              {t(
                                'Complete the required fields to preview YAML.'
                              )}
                            </p>
                          ))}
                      </form>
                    </Form>
                  </CardContent>
                </Card>
              </TabsContent>
              <TabsContent value='advisory' className='min-w-0'>
                <Card>
                  <CardHeader>
                    <CardTitle>{t('AI-assisted draft')}</CardTitle>
                    <CardDescription>
                      {t(
                        'Generate an advisory draft, then review and submit the manual form separately.'
                      )}
                    </CardDescription>
                  </CardHeader>
                  <CardContent className='space-y-4'>
                    <p className='text-sm text-muted-foreground'>
                      {t('Advisory provider')} {health.data?.aiProvider || '—'}
                    </p>
                    {!selected?.ready && (
                      <Alert>
                        <AlertDescription>
                          {t(
                            'Select a Ready EnvironmentClass in Manual configuration first.'
                          )}
                        </AlertDescription>
                      </Alert>
                    )}
                    <div className='space-y-2'>
                      <Label htmlFor='advisory-description'>
                        {t('Describe your environment')}
                      </Label>
                      <Textarea
                        id='advisory-description'
                        rows={5}
                        value={description}
                        onChange={(event) => setDescription(event.target.value)}
                        aria-describedby='advisory-limit'
                      />
                      <p
                        id='advisory-limit'
                        className={
                          bytes > 4000
                            ? 'text-sm text-destructive'
                            : 'text-sm text-muted-foreground'
                        }
                      >
                        {t('{{bytes}} / 4000 bytes', { bytes })}
                      </p>
                    </div>
                    <Button
                      type='button'
                      disabled={
                        !description.trim() ||
                        bytes > 4000 ||
                        !selected?.ready ||
                        generation.isPending
                      }
                      onClick={() => void generate()}
                    >
                      <Sparkles />
                      {t(
                        generation.isPending ? 'Generating…' : 'Generate draft'
                      )}
                    </Button>
                    {generation.isError && (
                      <ApiErrorNotice error={generation.error} />
                    )}
                    {currentDraft && (
                      <div className='space-y-3' role='status'>
                        {[
                          ...(currentDraft.errors ?? []),
                          ...(currentDraft.warnings ?? []),
                        ].map((message, index) => (
                          <p key={index} className='text-sm break-words'>
                            {t(message)}
                          </p>
                        ))}
                        {currentDraft.yaml && (
                          <CodeBlock label={t('Draft YAML')}>
                            {currentDraft.yaml}
                          </CodeBlock>
                        )}
                        {currentDraft.valid && (
                          <Button
                            variant='outline'
                            onClick={() => {
                              form.reset(draftFields(currentDraft.intent))
                              setTab('manual')
                              void form.trigger()
                            }}
                          >
                            {t('Use draft in form')}
                          </Button>
                        )}
                      </div>
                    )}
                  </CardContent>
                </Card>
              </TabsContent>
              <Card className='min-w-0'>
                <CardHeader>
                  <CardTitle>{t('Class constraints')}</CardTitle>
                  <CardDescription>
                    {selected?.name ||
                      t('Select a class to view its target and limits.')}
                  </CardDescription>
                </CardHeader>
                {selected && (
                  <CardContent>
                    <Facts
                      values={[
                        [t('Target'), selected.targetCluster],
                        [t('Default region'), selected.defaultRegion],
                        [t('Class version'), selected.version],
                        [
                          t('Minimum nodes'),
                          selected.capacityBounds.minNodeCount ?? 0,
                        ],
                        [
                          t('Maximum nodes'),
                          selected.capacityBounds.maxNodeCount ||
                            t('Unbounded'),
                        ],
                        [t('Environments using class'), selected.usageCount],
                        [
                          t('Environment limit'),
                          selected.capacityBounds.maxEnvironments ||
                            t('Unbounded'),
                        ],
                      ]}
                    />
                  </CardContent>
                )}
              </Card>
            </div>
          </Tabs>
        </>
      )}
    </Page>
  )
}
