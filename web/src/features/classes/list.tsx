import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { Plus } from 'lucide-react'
import type { ClassInfo } from '@/domain/api'
import { classesQuery } from '@/domain/queries'
import { useI18n } from '@/context/language'
import { Button } from '@/components/ui/button'
import {
  ApiErrorNotice,
  EmptyState,
  Page,
  RouteLoading,
  StatusBadge,
} from '@/components/console'
import { DataTableColumnHeader } from '@/components/data-table/column-header'
import { ResourceTable } from '@/components/data-table/resource-table'

export function Classes() {
  const { t } = useI18n()
  const query = useQuery(classesQuery())
  const columns: ColumnDef<ClassInfo>[] = [
    {
      accessorKey: 'name',
      enableHiding: false,
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Name')} />
      ),
      cell: ({ row }) => (
        <Link
          to='/classes/$name'
          params={{ name: row.original.name }}
          className='font-medium hover:underline'
        >
          {row.original.name}
        </Link>
      ),
    },
    {
      accessorKey: 'version',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Version')} />
      ),
    },
    {
      accessorKey: 'provider',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Provider')} />
      ),
    },
    {
      accessorKey: 'targetCluster',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Target cluster')} />
      ),
    },
    {
      accessorKey: 'usageCount',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Environments')} />
      ),
    },
    {
      id: 'State',
      accessorFn: (item) =>
        item.deleting ? 'Deleting' : item.ready ? 'Ready' : 'NotReady',
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('State')} />
      ),
      cell: ({ getValue }) => <StatusBadge value={getValue<string>()} />,
    },
  ]
  return (
    <Page
      title={t('Environment classes')}
      description={t(
        'Versioned policies for targets, Terraform execution, capacity and stateful workloads.'
      )}
      actions={
        <>
          <Button asChild variant='outline'>
            <Link to='/templates'>{t('Templates')}</Link>
          </Button>
          <Button asChild>
            <Link to='/classes/new'>
              <Plus />
              {t('Create class')}
            </Link>
          </Button>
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
      {query.data &&
        (query.data.length ? (
          <ResourceTable
            data={query.data}
            columns={columns}
            identity={(item) => item.uid}
            search={(item) =>
              [
                item.name,
                item.version,
                item.provider,
                item.targetCluster,
                item.readyReason,
              ].join(' ')
            }
            searchPlaceholder={t('Filter classes…')}
          />
        ) : (
          <EmptyState
            title={t('No environment classes yet')}
            description={t('Start from a published class template.')}
          />
        ))}
    </Page>
  )
}
