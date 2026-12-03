import { Link, useLocation } from '@tanstack/react-router'
import { useI18n } from '@/context/language'
import {
  SidebarGroup,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from '@/components/ui/sidebar'
import type { NavigationGroup } from './data/sidebar-data'

export function NavGroup({ title, items }: NavigationGroup) {
  const { t } = useI18n()
  const { setOpenMobile } = useSidebar()
  const pathname = useLocation({
    select: (location) => location.pathname.replace(/\/$/, '') || '/',
  })

  return (
    <SidebarGroup>
      <SidebarGroupLabel>{t(title)}</SidebarGroupLabel>
      <SidebarMenu>
        {items.map(({ title, url, icon: Icon }) => {
          const label = t(title)
          const active =
            pathname === url ||
            (url === '/environments' &&
              pathname.startsWith('/environments/') &&
              pathname !== '/environments/new') ||
            (url === '/classes' && pathname.startsWith('/classes/'))

          return (
            <SidebarMenuItem key={url}>
              <SidebarMenuButton asChild isActive={active} tooltip={label}>
                <Link to={url} onClick={() => setOpenMobile(false)}>
                  <Icon />
                  <span>{label}</span>
                </Link>
              </SidebarMenuButton>
            </SidebarMenuItem>
          )
        })}
      </SidebarMenu>
    </SidebarGroup>
  )
}
