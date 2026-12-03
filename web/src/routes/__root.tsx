import { type QueryClient } from '@tanstack/react-query'
import {
  createRootRouteWithContext,
  Outlet,
  useRouterState,
} from '@tanstack/react-router'
import { Toaster } from '@/components/ui/sonner'
import { RouteLoading } from '@/components/console'
import { GeneralError } from '@/features/errors/general-error'
import { NotFoundError } from '@/features/errors/not-found-error'

function NavigationProgress() {
  const pending = useRouterState({
    select: (state) => state.status === 'pending',
  })
  return pending ? (
    <div
      aria-hidden='true'
      className='pointer-events-none fixed inset-x-0 top-0 z-[100] h-0.5 animate-pulse bg-muted-foreground motion-reduce:animate-none'
    />
  ) : null
}

export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()(
  {
    component: () => (
      <>
        <NavigationProgress />
        <Outlet />
        <Toaster duration={5000} />
      </>
    ),
    notFoundComponent: NotFoundError,
    errorComponent: GeneralError,
    pendingComponent: RouteLoading,
  }
)
