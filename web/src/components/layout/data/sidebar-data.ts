import {
  Boxes,
  LayoutDashboard,
  Layers3,
  ListPlus,
  Server,
  Settings2,
} from 'lucide-react'
import type { LinkProps } from '@tanstack/react-router'

export type NavigationGroup = {
  title: string
  items: {
    title: string
    url: NonNullable<LinkProps['to']>
    icon: typeof LayoutDashboard
  }[]
}

export const navGroups: NavigationGroup[] = [
  {
    title: 'Overview',
    items: [{ title: 'Dashboard', url: '/', icon: LayoutDashboard }],
  },
  {
    title: 'Platform',
    items: [
      { title: 'Environments', url: '/environments', icon: Server },
      {
        title: 'Environment Builder',
        url: '/environments/new',
        icon: ListPlus,
      },
      { title: 'Environment Classes', url: '/classes', icon: Layers3 },
      { title: 'Class Templates', url: '/templates', icon: Boxes },
    ],
  },
  {
    title: 'Console',
    items: [{ title: 'Settings', url: '/settings', icon: Settings2 }],
  },
]
