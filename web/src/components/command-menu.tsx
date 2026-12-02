import { useNavigate } from '@tanstack/react-router'
import { ArrowRight, Laptop, Moon, Sun } from 'lucide-react'
import { useI18n } from '@/context/language'
import { useSearch } from '@/context/search-provider'
import { useTheme } from '@/context/theme-provider'
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/components/ui/command'
import { ScrollArea } from '@/components/ui/scroll-area'
import { navGroups } from './layout/data/sidebar-data'

export function CommandMenu() {
  const navigate = useNavigate()
  const { setTheme } = useTheme()
  const { open, setOpen } = useSearch()
  const { t } = useI18n()

  return (
    <CommandDialog
      modal
      open={open}
      onOpenChange={setOpen}
      title={t('Command palette')}
      description={t('Find a Console page or change theme.')}
    >
      <CommandInput placeholder={t('Type a command or search...')} />
      <CommandList>
        <ScrollArea type='hover' className='h-72 pe-1'>
          <CommandEmpty>{t('No results found.')}</CommandEmpty>
          {navGroups.map((group) => (
            <CommandGroup key={group.title} heading={t(group.title)}>
              {group.items.map(
                (item) =>
                  item.url && (
                    <CommandItem
                      key={item.url}
                      value={t(item.title)}
                      onSelect={() => {
                        setOpen(false)
                        void navigate({ to: item.url })
                      }}
                    >
                      <ArrowRight className='size-3 text-muted-foreground' />{' '}
                      {t(item.title)}
                    </CommandItem>
                  )
              )}
            </CommandGroup>
          ))}
          <CommandSeparator />
          <CommandGroup heading={t('Theme')}>
            {(
              [
                ['light', 'Light', Sun],
                ['dark', 'Dark', Moon],
                ['system', 'System', Laptop],
              ] as const
            ).map(([value, title, Icon]) => (
              <CommandItem
                key={value}
                onSelect={() => {
                  setOpen(false)
                  setTheme(value)
                }}
              >
                <Icon /> {t(title)}
              </CommandItem>
            ))}
          </CommandGroup>
        </ScrollArea>
      </CommandList>
    </CommandDialog>
  )
}
