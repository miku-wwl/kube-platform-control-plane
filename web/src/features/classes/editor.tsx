import { useState } from 'react'
import { useForm, useWatch, type FieldPath } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { ArrowLeft, Check, ChevronDown, FileCode } from 'lucide-react'
import { toast } from 'sonner'
import type {
  ClassDetail,
  ClassValidation,
  ClassValidationDiagnostic,
} from '@/domain/api'
import {
  classFormInput,
  classFormSchema,
  classRequest,
  type ClassFormInput,
  type ClassRequest,
} from '@/domain/class-input'
import { classDiagnosticMessage } from '@/domain/class-validation'
import {
  classesQuery,
  classQuery,
  mutationRequest,
  templatesQuery,
} from '@/domain/queries'
import { availableClassName, recommendClass, release } from '@/domain/release'
import { useI18n } from '@/context/language'
import { useSafeMutation } from '@/hooks/use-safe-mutation'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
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
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Textarea } from '@/components/ui/textarea'
import {
  ApiErrorNotice,
  CodeBlock,
  EmptyState,
  Page,
  RouteLoading,
} from '@/components/console'
import { TemplateSave } from './template-save'

export function ClassEditor({
  from,
  template,
}: {
  from?: string
  template?: string
}) {
  const { t } = useI18n()
  const inventory = useQuery(classesQuery())
  const copy = useQuery({ ...classQuery(from || ''), enabled: !!from })
  const starter = !template || template.startsWith('builtin:')
  const saved = useQuery({
    ...templatesQuery(),
    enabled: !!template && !starter && !from,
  })
  const source = from
    ? copy.data
    : saved.data?.find((item) => item.name === template)
  const invalidSource =
    !source && (from ? copy.isSuccess : !starter && saved.isSuccess)
  const errors = [inventory.error, from ? copy.error : saved.error].filter(
    (error): error is Error => !!error
  )
  const names = inventory.data?.map((item) => item.name) ?? []
  const profile =
    template === 'builtin:small'
      ? 'small'
      : template === 'builtin:team'
        ? 'team'
        : 'release'
  const proposed = source
    ? source.name + '-next'
    : profile === 'release'
      ? release.example.metadata.name
      : 'local-' + profile + '-' + release.version.replaceAll('.', '-')
  const ready =
    inventory.data &&
    !source?.redacted &&
    !invalidSource &&
    (source || (!from && starter))
  return (
    <Page
      title={t('Create class')}
      description={t(
        'Validate a versioned configuration before creating an EnvironmentClass.'
      )}
      actions={
        <>
          <Button asChild variant='outline'>
            <Link to='/classes'>
              <ArrowLeft />
              {t('Classes')}
            </Link>
          </Button>
          <Button asChild variant='outline'>
            <Link to='/templates'>{t('Choose a template')}</Link>
          </Button>
        </>
      }
    >
      {errors.map((error, index) => (
        <ApiErrorNotice error={error} key={index} />
      ))}
      {(inventory.isPending ||
        (from && copy.isPending) ||
        (template && !starter && !from && saved.isPending)) && <RouteLoading />}
      {invalidSource && (
        <EmptyState title={t('Template or source class not found')} />
      )}
      {source?.redacted && (
        <EmptyState
          title={t(
            'The API redacted this configuration. Choose a different source.'
          )}
        />
      )}
      {ready && (
        <EditorForm
          key={(source?.uid || profile) + ':' + (from ? 'copy' : 'new')}
          initial={classFormInput(
            availableClassName(proposed, names),
            source?.spec ?? recommendClass(profile)
          )}
          from={from}
          starter={!source}
        />
      )}
    </Page>
  )
}

function EditorForm({
  initial,
  from,
  starter,
}: {
  initial: ClassFormInput
  from?: string
  starter: boolean
}) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const form = useForm<ClassFormInput>({
    resolver: zodResolver(classFormSchema),
    defaultValues: initial,
    mode: 'onBlur',
  })
  const values = useWatch({ control: form.control })
  const parsed = classFormSchema.safeParse(values)
  const current = parsed.success ? classRequest(parsed.data) : undefined
  const fingerprint = current && JSON.stringify(current)
  const [checked, setChecked] = useState<{
    fingerprint: string
    result: ClassValidation
  }>()
  const validation =
    checked?.fingerprint === fingerprint ? checked?.result : undefined
  const validate = useSafeMutation((body: ClassRequest) =>
    mutationRequest<ClassValidation>('/api/classes/validate', 'POST', body)
  )
  const create = useSafeMutation(
    (body: ClassRequest) =>
      mutationRequest<ClassDetail>('/api/classes', 'POST', body),
    ['classes']
  )
  const busy = create.isPending || validate.isPending

  const text = (
    name: FieldPath<ClassFormInput>,
    label: string,
    numeric = false
  ) => (
    <FormField
      key={name}
      control={form.control}
      name={name}
      render={({ field }) => (
        <FormItem className='min-w-0'>
          <FormLabel>{t(label)}</FormLabel>
          <FormControl>
            <Input
              name={field.name}
              ref={field.ref}
              onBlur={field.onBlur}
              autoComplete='off'
              type={numeric ? 'number' : 'text'}
              inputMode={numeric ? 'numeric' : 'text'}
              value={
                typeof field.value === 'string' ||
                typeof field.value === 'number'
                  ? String(field.value)
                  : ''
              }
              onChange={(event) =>
                field.onChange(
                  numeric
                    ? event.target.value === ''
                      ? null
                      : Number(event.target.value)
                    : event.target.value
                )
              }
            />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  )
  const json = (name: 'executionJSON' | 'runtimeJSON', label: string) => (
    <FormField
      name={name}
      control={form.control}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t(label)}</FormLabel>
          <FormControl>
            <Textarea
              {...field}
              rows={7}
              spellCheck={false}
              className='max-w-full font-mono text-xs'
            />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  )

  async function check(input: ClassFormInput) {
    const body = classRequest(input)
    setChecked(undefined)
    try {
      const result = await validate.submit(body)
      if (result) setChecked({ fingerprint: JSON.stringify(body), result })
    } catch {
      /* Keep the API diagnostic visible in the review panel. */
    }
  }

  async function submit(input: ClassFormInput) {
    if (busy) return
    const body = classRequest(input)
    if (!validation?.valid || fingerprint !== JSON.stringify(body)) return
    try {
      const result = await create.submit(body)
      if (!result) return
      toast.success(t('Class created'))
      await navigate({ to: '/classes/$name', params: { name: result.name } })
    } catch {
      /* Keep the form state for review. */
    }
  }

  return (
    <Form {...form}>
      <form
        noValidate
        onSubmit={form.handleSubmit(submit)}
        className='grid min-w-0 items-start gap-5 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]'
      >
        <fieldset disabled={busy} className='min-w-0 space-y-4'>
          <Card>
            <CardHeader>
              <CardTitle>{t('Class identity')}</CardTitle>
              <CardDescription>
                {from
                  ? t(
                      'Create a separate class from {{name}}. Existing environments keep their current reference.',
                      { name: from }
                    )
                  : t(
                      'New classes become available after controller reconciliation.'
                    )}
              </CardDescription>
            </CardHeader>
            <CardContent className='grid gap-4 sm:grid-cols-2'>
              {text('name', 'Class name')}
              {text('spec.version', 'Version')}
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle>{t('Target configuration')}</CardTitle>
              {starter && (
                <CardDescription>
                  {t(
                    'Replace the example target UID and emulator settings with values from your deployment.'
                  )}
                </CardDescription>
              )}
            </CardHeader>
            <CardContent className='grid gap-4 sm:grid-cols-2'>
              <FormField
                name='spec.target.provider'
                control={form.control}
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Provider')}</FormLabel>
                    <Select
                      value={field.value}
                      onValueChange={field.onChange}
                      disabled={busy}
                    >
                      <FormControl>
                        <SelectTrigger ref={field.ref} className='w-full'>
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value='kubernetes'>Kubernetes</SelectItem>
                        <SelectItem value='kind'>Kind</SelectItem>
                        <SelectItem value='aws'>AWS</SelectItem>
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />
              {text('spec.target.clusterName', 'Target cluster')}
              {text('spec.target.account', 'Account')}
              {text('spec.target.region', 'Default region')}
              {text('spec.target.incarnationID', 'Target incarnation UID')}
              {text(
                'spec.target.connectionProfileRef',
                'Connection profile reference'
              )}
              {text('regions', 'Allowed regions (comma-separated)')}
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle>{t('Capacity and approval')}</CardTitle>
            </CardHeader>
            <CardContent className='grid gap-4 sm:grid-cols-2'>
              {text('spec.capacityBounds.minNodeCount', 'Minimum nodes', true)}
              {text('spec.capacityBounds.maxNodeCount', 'Maximum nodes', true)}
              {text(
                'spec.capacityBounds.maxEnvironments',
                'Environment limit',
                true
              )}
              {text(
                'spec.capacityBounds.maxConcurrentPlans',
                'Concurrent plans',
                true
              )}
              {text(
                'spec.capacityBounds.maxConcurrentApplies',
                'Concurrent applies',
                true
              )}
              <FormField
                name='spec.approvalPolicy'
                control={form.control}
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Approval policy')}</FormLabel>
                    <Select
                      value={field.value}
                      onValueChange={field.onChange}
                      disabled={busy}
                    >
                      <FormControl>
                        <SelectTrigger ref={field.ref} className='w-full'>
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value='Manual'>{t('Manual')}</SelectItem>
                        <SelectItem value='Automatic'>
                          {t('Automatic')}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </CardContent>
          </Card>
          <Card>
            <CardContent>
              <details>
                <summary className='flex cursor-pointer items-center gap-2 text-sm font-semibold'>
                  <ChevronDown className='size-4' />
                  {t('Source, backend and Runner')}
                </summary>
                <div className='mt-4 grid gap-4 sm:grid-cols-2'>
                  {text('spec.source.url', 'Source repository URL')}
                  {text('spec.source.revision', 'Pinned source commit')}
                  {text('spec.source.path', 'Terraform directory')}
                  {text(
                    'spec.backend.configRef.name',
                    'Backend configuration name'
                  )}
                  {text('spec.backend.lockTimeout', 'Lock timeout')}
                  {text(
                    'spec.runnerProfile.serviceAccountName',
                    'Runner service account'
                  )}
                  {text('spec.runnerProfile.image', 'Runner image')}
                  {text(
                    'spec.runnerProfile.imageDigest',
                    'Runner image digest'
                  )}
                  {text(
                    'spec.runnerProfile.terraformVersion',
                    'Terraform version'
                  )}
                  {text('spec.executor.executionTimeout', 'Execution timeout')}
                  {text('spec.executor.workDir', 'Executor working directory')}
                  {text(
                    'spec.executor.parallelism',
                    'Terraform parallelism',
                    true
                  )}
                  {text('spec.executor.runtimeOS', 'Runtime OS')}
                  {text(
                    'spec.executor.runtimeArchitecture',
                    'Runtime architecture'
                  )}
                  {text(
                    'spec.runnerProfile.managementRoleARN',
                    'Management role ARN'
                  )}
                </div>
              </details>
            </CardContent>
          </Card>
          <Card>
            <CardContent>
              <details>
                <summary className='flex cursor-pointer items-center gap-2 text-sm font-semibold'>
                  <ChevronDown className='size-4' />
                  {t('Runtime and advanced settings')}
                </summary>
                <div className='mt-4 space-y-4'>
                  <div className='grid gap-4 sm:grid-cols-2'>
                    {text('spec.target.clusterID', 'Cluster ID')}
                    {text('spec.target.clusterARN', 'Cluster ARN')}
                    {text('spec.target.executionRoleARN', 'Execution role ARN')}
                    {text('spec.target.runtimeRoleARN', 'Runtime role ARN')}
                    {text(
                      'spec.runtimeProfile.operatorImage',
                      'Operator image'
                    )}
                    {text(
                      'spec.runtimeProfile.operatorImageDigest',
                      'Operator image digest'
                    )}
                    {text(
                      'spec.runtimeProfile.operatorManifestRef',
                      'Operator manifest reference'
                    )}
                    {text('spec.runtimeProfile.valkeyImage', 'Valkey image')}
                    {text(
                      'spec.runtimeProfile.valkeyStorageClass',
                      'Storage class'
                    )}
                    {text(
                      'spec.runtimeProfile.valkeyStorageSize',
                      'Storage size'
                    )}
                    {text(
                      'spec.runtimeProfile.networkPolicyProfile',
                      'Network policy profile'
                    )}
                    {text('spec.dataRetentionPolicy', 'Data retention policy')}
                  </div>
                  <Separator />
                  {json(
                    'executionJSON',
                    'Emulator execution profile and module inputs (JSON)'
                  )}
                  {json('runtimeJSON', 'Runtime resources (JSON, optional)')}
                </div>
              </details>
            </CardContent>
          </Card>
        </fieldset>
        <Card className='min-w-0'>
          <CardHeader>
            <CardTitle>{t('Validation and YAML')}</CardTitle>
            <CardDescription>
              {t(
                'Validate the current form with the Platform API to review diagnostics and YAML.'
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <div className='flex flex-wrap gap-2'>
              <Button
                type='button'
                variant='outline'
                disabled={busy}
                onClick={() => void form.handleSubmit(check)()}
              >
                <Check />
                {t(
                  validate.isPending ? 'Validating…' : 'Validate configuration'
                )}
              </Button>
              <Button type='submit' disabled={!validation?.valid || busy}>
                {t(create.isPending ? 'Submitting…' : 'Create class')}
              </Button>
            </div>
            {form.formState.isSubmitted &&
              Object.keys(form.formState.errors).length > 0 && (
                <p role='alert' className='text-sm text-destructive'>
                  {t('Review the highlighted form fields.')}
                </p>
              )}
            {validate.isError && <ApiErrorNotice error={validate.error} />}
            {create.isError && <ApiErrorNotice error={create.error} />}
            {validation && <Diagnostics validation={validation} />}
            {validation?.yaml && (
              <CodeBlock label={t('Class YAML')}>{validation.yaml}</CodeBlock>
            )}
            {validation?.valid && current && (
              <TemplateSave name={current.name} spec={current.spec} />
            )}
            {!validation && (
              <p className='flex items-center gap-2 text-sm text-muted-foreground'>
                <FileCode className='size-4' />
                {t('YAML appears after validation.')}
              </p>
            )}
          </CardContent>
        </Card>
      </form>
    </Form>
  )
}

function Diagnostics({ validation }: { validation: ClassValidation }) {
  const { t } = useI18n()
  const rows = (
    details: ClassValidationDiagnostic[] | undefined,
    messages: string[]
  ) =>
    messages.map((message, i) => (
      <li key={i}>
        {details?.[i] && (
          <code className='me-1 text-xs [overflow-wrap:anywhere]'>
            {details[i].field}
          </code>
        )}
        {classDiagnosticMessage(details?.[i], message, t)}
        {details?.[i] &&
          details[i].message !==
            classDiagnosticMessage(details[i], message, t) && (
            <details className='my-1'>
              <summary className='cursor-pointer'>
                {t('Technical details')}
              </summary>
              <p className='[overflow-wrap:anywhere]'>{details[i].message}</p>
            </details>
          )}
      </li>
    ))
  return (
    <div className='space-y-3'>
      <Alert variant={validation.valid ? 'default' : 'destructive'}>
        <AlertTitle>
          {t(
            validation.valid
              ? 'Configuration validation passed'
              : 'Fix these configuration errors'
          )}
        </AlertTitle>
        {validation.errors.length > 0 && (
          <AlertDescription>
            <ul className='list-disc ps-4'>
              {rows(validation.errorDetails, validation.errors)}
            </ul>
          </AlertDescription>
        )}
      </Alert>
      {validation.warnings.length > 0 && (
        <Alert>
          <AlertTitle>{t('Warnings')}</AlertTitle>
          <AlertDescription>
            <ul className='list-disc ps-4'>
              {rows(validation.warningDetails, validation.warnings)}
            </ul>
          </AlertDescription>
        </Alert>
      )}
    </div>
  )
}
