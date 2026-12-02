import { type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { AlertCircle, Inbox } from 'lucide-react'
import { APIError } from '@/domain/api'
import { statusLabel } from '@/domain/status'
import { cn } from '@/lib/utils'
import { useI18n } from '@/context/language'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { ConfigDrawer } from '@/components/config-drawer'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'

export function ConsoleHeader({
  overview = false,
  children,
}: {
  overview?: boolean
  children?: ReactNode
}) {
  const { t } = useI18n()
  return (
    <Header fixed>
      {overview && (
        <nav
          aria-label={t('Overview navigation')}
          className='me-auto hidden items-center gap-6 text-sm lg:flex'
        >
          <Link to='/' className='font-medium'>
            {t('Overview')}
          </Link>
          <Link
            to='/environments'
            className='text-muted-foreground hover:text-foreground'
          >
            {t('Environments')}
          </Link>
          <Link
            to='/classes'
            className='text-muted-foreground hover:text-foreground'
          >
            {t('Classes')}
          </Link>
          <Link
            to='/templates'
            className='text-muted-foreground hover:text-foreground'
          >
            {t('Templates')}
          </Link>
        </nav>
      )}
      <Search placeholder={t('Search')} className={overview ? '' : 'me-auto'} />
      <ThemeSwitch />
      <ConfigDrawer />
      {children}
    </Header>
  )
}

export function Page({
  title,
  description,
  actions,
  children,
  className,
  titleClassName,
  overview = false,
}: {
  title: string
  description?: string
  actions?: ReactNode
  children: ReactNode
  className?: string
  titleClassName?: string
  overview?: boolean
}) {
  const { t } = useI18n()
  return (
    <>
      <ConsoleHeader overview={overview} />
      <Main
        id='main-content'
        tabIndex={-1}
        className={cn('min-w-0 outline-none', className)}
      >
        <div className='mb-4 flex flex-wrap items-end justify-between gap-3 sm:mb-6'>
          <div className='min-w-0'>
            <h1
              className={cn(
                'text-2xl font-bold tracking-tight [overflow-wrap:anywhere]',
                titleClassName
              )}
            >
              {title}
            </h1>
            {description && (
              <p className='text-muted-foreground'>{description}</p>
            )}
          </div>
          {(actions || __KPCP_FIXTURE__) && (
            <div className='flex flex-wrap items-center gap-2'>
              {__KPCP_FIXTURE__ && (
                <Badge
                  variant='outline'
                  className='border-amber-400 text-amber-700 dark:text-amber-300'
                >
                  <span className='sm:hidden'>{t('Fixture')}</span>
                  <span className='hidden sm:inline'>{t('Fixture data')}</span>
                </Badge>
              )}
              {actions}
            </div>
          )}
        </div>
        {children}
      </Main>
    </>
  )
}

export function RouteLoading() {
  const { t } = useI18n()
  return (
    <div className='space-y-4 p-4' role='status' aria-label={t('Loading…')}>
      <Skeleton className='h-7 w-48' />
      <Skeleton className='h-36 w-full' />
      <Skeleton className='h-36 w-full' />
    </div>
  )
}

export function ApiErrorNotice({
  error,
  retry,
}: {
  error: Error
  retry?: () => void
}) {
  const { t } = useI18n()
  const code = error instanceof APIError ? error.code : undefined
  const offline =
    code === 'APIUnavailable' ||
    code === 'KubernetesReadFailed' ||
    (error instanceof APIError && error.status === 503)
  return (
    <Alert variant='destructive' role='alert'>
      <AlertCircle />
      <AlertTitle>
        {t(offline ? 'API unavailable' : 'Request failed')}
      </AlertTitle>
      <AlertDescription className='break-words'>
        {code && <code className='block text-xs'>{code}</code>}
        <span>{t(error.message)}</span>
        {retry && (
          <Button type='button' variant='outline' size='sm' onClick={retry}>
            {t('Retry')}
          </Button>
        )}
      </AlertDescription>
    </Alert>
  )
}

export function EmptyState({
  title,
  description,
  action,
}: {
  title: string
  description?: string
  action?: ReactNode
}) {
  return (
    <div className='flex min-h-36 flex-col items-center justify-center gap-2 rounded-md border border-dashed p-5 text-center'>
      <Inbox className='size-5 text-muted-foreground' aria-hidden='true' />
      <p className='text-sm font-medium'>{title}</p>
      {description && (
        <p className='text-sm text-muted-foreground'>{description}</p>
      )}
      {action}
    </div>
  )
}

const good = ['Ready', 'Succeeded', 'Approved', 'NoChange', 'Healthy', 'True']
const warning = [
  'Pending',
  'Required',
  'WaitingApproval',
  'Recorded',
  'Progressing',
  'ReconciliationPending',
  'Planning',
  'Running',
  'Deleting',
  'ChangesPresent',
]
const bad = [
  'Failed',
  'PlanFailed',
  'Indeterminate',
  'RecoveryRequired',
  'Blocked',
  'Rejected',
]

export function StatusBadge({
  value,
  className,
}: {
  value?: string | null
  className?: string
}) {
  const { t } = useI18n()
  const label = value || 'Unknown'
  return (
    <Badge
      variant='outline'
      className={cn(
        'max-w-full gap-1.5 whitespace-normal',
        good.includes(label) &&
          'border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-300',
        warning.includes(label) &&
          'border-amber-500/35 bg-amber-500/10 text-amber-800 dark:text-amber-300',
        bad.includes(label) &&
          'border-destructive/30 bg-destructive/10 text-destructive',
        className
      )}
    >
      <span className='size-1.5 shrink-0 rounded-full bg-current' />
      {t(statusLabel(label))}
    </Badge>
  )
}

export function Facts({ values }: { values: [string, ReactNode][] }) {
  return (
    <dl className='divide-y text-sm'>
      {values.map(([label, value]) => (
        <div
          className='grid gap-1 py-2.5 sm:grid-cols-[10rem_minmax(0,1fr)] sm:gap-4'
          key={label}
        >
          <dt className='text-muted-foreground'>{label}</dt>
          <dd className='min-w-0 break-words'>{value ?? '—'}</dd>
        </div>
      ))}
    </dl>
  )
}

export function Code({ children }: { children: ReactNode }) {
  return (
    <code className='text-xs [overflow-wrap:anywhere]'>{children ?? '—'}</code>
  )
}

export function CodeBlock({
  children,
  label,
}: {
  children: ReactNode
  label?: string
}) {
  return (
    <pre
      tabIndex={0}
      aria-label={label}
      className='max-h-96 max-w-full overflow-auto rounded-md border bg-muted/50 p-4 text-xs leading-relaxed'
    >
      <code>{children}</code>
    </pre>
  )
}
