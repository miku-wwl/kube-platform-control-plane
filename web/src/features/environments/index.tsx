import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { type ColumnDef } from '@tanstack/react-table'
import { Ellipsis, Plus } from 'lucide-react'
import type { Environment } from '@/domain/api'
import { inventoryQuery } from '@/domain/queries'
import { statusLabel } from '@/domain/status'
import { formatDate } from '@/lib/format-date'
import { useI18n } from '@/context/language'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  ApiErrorNotice,
  EmptyState,
  Page,
  RouteLoading,
  StatusBadge,
} from '@/components/console'
import { DataTableColumnHeader } from '@/components/data-table/column-header'
import { ResourceTable } from '@/components/data-table/resource-table'

const identity = (item: Environment) => item.uid
const search = (item: Environment) =>
  [
    item.name,
    item.namespace,
    item.class,
    item.target.clusterName,
    item.target.region,
    item.infrastructure,
    item.runtime,
    item.phase,
    item.latestTerraformRun?.outcome,
  ].join(' ')

export function Environments() {
  const { t, language } = useI18n()
  const query = useQuery(inventoryQuery())
  const environments = query.data ?? []
  const columns: ColumnDef<Environment>[] = [
    {
      accessorKey: 'name',
      enableHiding: false,
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Name')} />
      ),
      cell: ({ row }) => (
        <Link
          to='/environments/$namespace/$name'
          params={row.original}
          className='block max-w-38 truncate font-medium hover:underline'
          title={row.original.name}
        >
          {row.original.name}
        </Link>
      ),
    },
    {
      accessorKey: 'namespace',
      cell: ({ getValue }) => (
        <span className='block max-w-28 truncate' title={getValue<string>()}>
          {getValue<string>()}
        </span>
      ),
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Namespace')} />
      ),
    },
    {
      accessorKey: 'class',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Class')} />
      ),
      cell: ({ row }) => (
        <span className='block max-w-44 truncate' title={row.original.class}>
          {row.original.class || '—'}
        </span>
      ),
    },
    {
      id: 'Target',
      accessorFn: (item) =>
        [item.target.clusterName, item.target.region]
          .filter(Boolean)
          .join(' · '),
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Target')} />
      ),
      cell: ({ getValue }) => (
        <span className='block max-w-40 truncate' title={getValue<string>()}>
          {getValue<string>() || '—'}
        </span>
      ),
    },
    {
      accessorKey: 'infrastructure',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Infrastructure')} />
      ),
      filterFn: (row, id, values: string[]) =>
        values.includes(row.getValue(id)),
      cell: ({ getValue }) => (
        <StatusBadge
          value={getValue<string>()}
          className='px-1.5 whitespace-nowrap'
        />
      ),
    },
    {
      accessorKey: 'runtime',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Runtime')} />
      ),
      cell: ({ getValue }) => (
        <StatusBadge
          value={getValue<string>()}
          className='px-1.5 whitespace-nowrap'
        />
      ),
    },
    {
      id: 'Approval',
      accessorFn: (item) => item.latestApproval || 'Unknown',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Approval')} />
      ),
      filterFn: (row, id, values: string[]) =>
        values.includes(row.getValue(id)),
      cell: ({ getValue }) => (
        <StatusBadge
          value={getValue<string>()}
          className='px-1.5 whitespace-nowrap'
        />
      ),
    },
    {
      id: 'Updated',
      accessorFn: (item) => item.lastTransitionTime || item.createdAt,
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Updated')} />
      ),
      cell: ({ getValue }) => (
        <time
          dateTime={getValue<string>()}
          title={formatDate(getValue<string>(), language)}
        >
          {formatDate(getValue<string>(), language, true)}
        </time>
      ),
    },
    {
      id: 'actions',
      enableHiding: false,
      cell: ({ row }) => (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant='ghost'
              size='icon'
              className='size-8'
              aria-label={t('Open row actions')}
            >
              <Ellipsis />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align='end'>
            <DropdownMenuItem asChild>
              <Link to='/environments/$namespace/$name' params={row.original}>
                {t('Open environment')}
              </Link>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ),
    },
  ]
  const filters = [
    {
      columnId: 'infrastructure',
      title: t('Infrastructure'),
      options: [...new Set(environments.map((item) => item.infrastructure))]
        .sort()
        .map((value) => ({ value, label: t(statusLabel(value)) })),
    },
    {
      columnId: 'Approval',
      title: t('Approval'),
      options: [
        ...new Set(
          environments.map((item) => item.latestApproval || 'Unknown')
        ),
      ]
        .sort()
        .map((value) => ({ value, label: t(statusLabel(value)) })),
    },
  ]
  return (
    <Page
      className='lg:flex lg:min-h-[calc(100svh-5rem)] lg:flex-col'
      title={t('Environments')}
      description={t(
        'Manage platform environments and review their reconciliation state.'
      )}
      actions={
        <Button asChild>
          <Link to='/environments/new'>
            <Plus />
            {t('New environment')}
          </Link>
        </Button>
      }
    >
      {query.isError && (
        <ApiErrorNotice
          error={query.error}
          retry={() => void query.refetch()}
        />
      )}
      {query.isPending && <RouteLoading />}
      {query.data &&
        (environments.length ? (
          <ResourceTable
            data={environments}
            columns={columns}
            identity={identity}
            search={search}
            searchPlaceholder={t('Filter environments…')}
            filters={filters}
            defaultSorting={[{ id: 'name', desc: false }]}
          />
        ) : (
          <EmptyState
            title={t('No environments')}
            description={t(
              'Create an environment from an EnvironmentClass to get started.'
            )}
          />
        ))}
    </Page>
  )
}
