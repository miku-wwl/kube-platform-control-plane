import { Link } from '@tanstack/react-router'
import { Box, Network } from 'lucide-react'
import { release } from '@/domain/release'
import { useI18n } from '@/context/language'
import { useLayout } from '@/context/layout-provider'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  useSidebar,
} from '@/components/ui/sidebar'
import { navGroups } from './data/sidebar-data'
import { NavGroup } from './nav-group'

export function AppSidebar() {
  const { t } = useI18n()
  const { collapsible, variant } = useLayout()
  const { setOpenMobile } = useSidebar()
  return (
    <Sidebar collapsible={collapsible} variant={variant}>
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size='lg' asChild tooltip='KPCP Console'>
              <Link to='/' onClick={() => setOpenMobile(false)}>
                <div className='flex aspect-square size-8 items-center justify-center rounded-lg bg-primary text-primary-foreground'>
                  <Box className='size-4' />
                </div>
                <div className='grid flex-1 text-start text-sm leading-tight'>
                  <span className='truncate font-semibold'>KPCP Console</span>
                  <span className='truncate text-xs'>
                    {t('Platform Control Plane')}
                  </span>
                </div>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        {navGroups.map((group) => (
          <NavGroup
            key={group.title}
            {...group}
            title={t(group.title)}
            items={group.items.map((item) => ({
              ...item,
              title: t(item.title),
            }))}
          />
        ))}
      </SidebarContent>
      <SidebarFooter>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton asChild tooltip={t('Console information')}>
              <Link
                to='/settings'
                search={{ section: 'about' }}
                onClick={() => setOpenMobile(false)}
              >
                <Network className='size-4' />
                <span>
                  {t('Release')} v{release.version}
                </span>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
