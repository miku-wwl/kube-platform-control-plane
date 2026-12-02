import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import { envPath, type EnvironmentDetail } from '@/domain/api'
import { nodeError } from '@/domain/environment-input'
import { classQuery, mutationRequest } from '@/domain/queries'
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
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { ApiErrorNotice, Facts } from '@/components/console'

export function CapacityEditor({ detail }: { detail: EnvironmentDetail }) {
  const { t } = useI18n()
  const [edit, setEdit] = useState<{
    uid: string
    generation: number
    nodeCount: string
  }>()
  const item = useQuery({
    ...classQuery(detail.class || ''),
    enabled: !!edit && !!detail.class,
  })
  const update = useSafeMutation(
    (body: { uid: string; generation: number; nodeCount: number }) =>
      mutationRequest(envPath(detail), 'PUT', body),
    ['environments', 'classes', 'runs', 'plans']
  )
  const stale =
    edit?.uid !== detail.uid || edit?.generation !== detail.generation
  const issue = edit && nodeError(edit.nodeCount, item.data?.capacityBounds)
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Capacity')}</CardTitle>
        <CardDescription>
          {t(
            'Change node count only. The control plane plans and reconciles the resulting generation.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <Sheet
          open={!!edit}
          onOpenChange={(open) => {
            if (update.isPending) return
            if (open) {
              update.reset()
              setEdit({
                uid: detail.uid,
                generation: detail.generation,
                nodeCount: String(detail.nodeCount),
              })
            } else setEdit(undefined)
          }}
        >
          <SheetTrigger asChild>
            <Button variant='outline' disabled={!detail.uid}>
              {t('Update capacity')}
            </Button>
          </SheetTrigger>
          <SheetContent className='w-full overflow-y-auto sm:max-w-md'>
            <SheetHeader>
              <SheetTitle>{t('Update capacity')}</SheetTitle>
              <SheetDescription>
                {detail.namespace}/{detail.name}
              </SheetDescription>
            </SheetHeader>
            {edit && (
              <form
                className='min-w-0 space-y-4 p-4 pt-0'
                noValidate
                onSubmit={async (event) => {
                  event.preventDefault()
                  if (
                    stale ||
                    issue ||
                    !item.data ||
                    item.isError ||
                    Number(edit.nodeCount) === detail.nodeCount
                  )
                    return
                  try {
                    if (
                      await update.submit({
                        ...edit,
                        nodeCount: Number(edit.nodeCount),
                      })
                    ) {
                      toast.success(t('Desired capacity updated'))
                      setEdit(undefined)
                    }
                  } catch {
                    /* The mutation error stays in the form. */
                  }
                }}
              >
                <Facts
                  values={[
                    [t('Generation'), edit.generation],
                    [
                      t('Minimum nodes'),
                      item.data?.capacityBounds.minNodeCount ?? 0,
                    ],
                    [
                      t('Maximum nodes'),
                      item.data?.capacityBounds.maxNodeCount || t('Unbounded'),
                    ],
                  ]}
                />
                <div className='space-y-2'>
                  <Label htmlFor='capacity-nodes'>{t('Node count')}</Label>
                  <Input
                    id='capacity-nodes'
                    inputMode='numeric'
                    aria-invalid={!!issue}
                    aria-describedby={issue ? 'capacity-error' : undefined}
                    disabled={update.isPending}
                    value={edit.nodeCount}
                    onChange={(event) =>
                      setEdit({ ...edit, nodeCount: event.target.value })
                    }
                  />
                  {issue && (
                    <p id='capacity-error' className='text-sm text-destructive'>
                      {t(issue)}
                    </p>
                  )}
                </div>
                {stale && (
                  <p role='alert' className='text-sm text-destructive'>
                    {t(
                      'The environment changed while this page was open. Refresh the detail and try again.'
                    )}
                  </p>
                )}
                {item.isError && (
                  <ApiErrorNotice
                    error={item.error}
                    retry={() => void item.refetch()}
                  />
                )}
                {update.isError && <ApiErrorNotice error={update.error} />}
                <Button
                  type='submit'
                  disabled={
                    !!issue ||
                    stale ||
                    update.isPending ||
                    !item.data ||
                    item.isError ||
                    Number(edit.nodeCount) === detail.nodeCount
                  }
                >
                  {t(update.isPending ? 'Submitting…' : 'Save capacity')}
                </Button>
              </form>
            )}
          </SheetContent>
        </Sheet>
      </CardContent>
    </Card>
  )
}
