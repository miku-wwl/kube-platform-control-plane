import { useId, useState } from 'react'
import { Trash2 } from 'lucide-react'
import { useI18n } from '@/context/language'
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ApiErrorNotice } from '@/components/console'

export function NamedDelete({
  name,
  uid,
  title,
  description,
  disabled,
  pending,
  error,
  execute,
  reset,
}: {
  name: string
  uid: string
  title: string
  description: string
  disabled?: boolean
  pending: boolean
  error: Error | null
  execute: (uid: string, name: string) => Promise<boolean>
  reset: () => void
}) {
  const { t } = useI18n()
  const id = useId()
  const [selection, setSelection] = useState<{ uid: string; name: string }>()
  const [typed, setTyped] = useState('')
  const stale = selection?.uid !== uid || selection?.name !== name
  const close = () => setSelection(undefined)
  return (
    <AlertDialog
      open={!!selection}
      onOpenChange={(open) => {
        if (pending) return
        if (open) {
          reset()
          setTyped('')
          setSelection({ uid, name })
        } else close()
      }}
    >
      <AlertDialogTrigger asChild>
        <Button type='button' variant='outline' disabled={disabled || !uid}>
          <Trash2 />
          {t('Delete')}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent className='max-h-[85svh] overflow-y-auto'>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        <div className='space-y-2'>
          <Label htmlFor={id} className='break-all'>
            {t('Type {{name}} to confirm', { name })}
          </Label>
          <Input
            id={id}
            autoComplete='off'
            value={typed}
            onChange={(event) => setTyped(event.target.value)}
            disabled={pending}
          />
        </div>
        {stale && (
          <p className='text-sm text-destructive'>
            {t(
              'The resource identity changed. Reopen the dialog before retrying.'
            )}
          </p>
        )}
        {error && <ApiErrorNotice error={error} />}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>
            {t('Cancel')}
          </AlertDialogCancel>
          <Button
            variant='destructive'
            disabled={pending || stale || typed !== name}
            onClick={async () => {
              if (
                selection &&
                !stale &&
                (await execute(selection.uid, selection.name))
              )
                close()
            }}
          >
            {t(pending ? 'Submitting…' : 'Confirm deletion')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
