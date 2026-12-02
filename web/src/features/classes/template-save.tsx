import { useState } from 'react'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { toast } from 'sonner'
import type { ClassSpec, ClassTemplate } from '@/domain/api'
import { dnsLabel } from '@/domain/environment-input'
import { mutationRequest } from '@/domain/queries'
import { useI18n } from '@/context/language'
import { useSafeMutation } from '@/hooks/use-safe-mutation'
import { Button } from '@/components/ui/button'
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
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import { ApiErrorNotice } from '@/components/console'

const byteLength = (text: string) => new TextEncoder().encode(text).length
const schema = z.object({
  name: z
    .string()
    .max(63, 'Use a Kubernetes namespace name.')
    .regex(dnsLabel, 'Use a Kubernetes namespace name.'),
  title: z
    .string()
    .trim()
    .min(1, 'Enter a template title.')
    .refine(
      (text) => byteLength(text) <= 120,
      'Keep the title within 120 bytes.'
    ),
  description: z
    .string()
    .trim()
    .refine(
      (text) => byteLength(text) <= 1000,
      'Keep the description within 1000 bytes.'
    ),
})
type Metadata = z.infer<typeof schema>

export function TemplateSave({
  name,
  spec,
}: {
  name: string
  spec: ClassSpec
}) {
  const { t } = useI18n()
  const [snapshot, setSnapshot] = useState<ClassSpec>()
  const form = useForm<Metadata>({
    resolver: zodResolver(schema),
    defaultValues: { name: '', title: '', description: '' },
  })
  const save = useSafeMutation(
    (body: Metadata & { spec: ClassSpec }) =>
      mutationRequest<ClassTemplate>('/api/class-templates', 'POST', body),
    ['templates']
  )
  return (
    <Sheet
      open={!!snapshot}
      onOpenChange={(open) => {
        if (save.isPending) return
        if (open) {
          save.reset()
          form.reset({
            name: name.replaceAll('.', '-').slice(0, 50).replace(/-+$/, ''),
            title: name.slice(0, 120),
            description: '',
          })
          setSnapshot(structuredClone(spec))
        } else setSnapshot(undefined)
      }}
    >
      <SheetTrigger asChild>
        <Button type='button' variant='outline'>
          {t('Save as template')}
        </Button>
      </SheetTrigger>
      <SheetContent className='w-full overflow-auto sm:max-w-md'>
        <SheetHeader>
          <SheetTitle>{t('Save class template')}</SheetTitle>
          <SheetDescription>
            {t('Store this configuration for reuse in new classes.')}
          </SheetDescription>
        </SheetHeader>
        {snapshot && (
          <Form {...form}>
            <form
              className='space-y-4 px-4'
              noValidate
              onSubmit={(event) => {
                event.stopPropagation()
                void form.handleSubmit(async (metadata) => {
                  try {
                    if (!(await save.submit({ ...metadata, spec: snapshot })))
                      return
                    toast.success(t('Class template saved'))
                    setSnapshot(undefined)
                  } catch {
                    /* Keep the API error next to the form. */
                  }
                })(event)
              }}
            >
              <fieldset disabled={save.isPending} className='space-y-4'>
                {(['name', 'title', 'description'] as const).map((key) => (
                  <FormField
                    key={key}
                    name={key}
                    control={form.control}
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t(
                            {
                              name: 'Template name',
                              title: 'Title',
                              description: 'Description',
                            }[key]
                          )}
                        </FormLabel>
                        <FormControl>
                          {key === 'description' ? (
                            <Textarea {...field} />
                          ) : (
                            <Input {...field} autoComplete='off' />
                          )}
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                ))}
              </fieldset>
              {save.isError && <ApiErrorNotice error={save.error} />}
              <Button type='submit' disabled={save.isPending}>
                {t(save.isPending ? 'Submitting…' : 'Save template')}
              </Button>
            </form>
          </Form>
        )}
      </SheetContent>
    </Sheet>
  )
}
