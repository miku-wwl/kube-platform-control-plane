import { Link } from '@tanstack/react-router'
import { ArrowUpRight } from 'lucide-react'
import type { TerraformRun } from '@/domain/api'
import type { EnvironmentIdentity } from '@/domain/queries'
import { useI18n } from '@/context/language'
import { Button } from '@/components/ui/button'

export function PlanLink({
  environment,
  run,
}: {
  environment: EnvironmentIdentity
  run: TerraformRun
}) {
  const { t } = useI18n()
  return (
    <Button variant='outline' size='sm' asChild>
      <Link
        to='/environments/$namespace/$name/plan/$run'
        params={{
          namespace: environment.namespace,
          name: environment.name,
          run: run.name,
        }}
      >
        {t(run.operation === 'Plan' ? 'Review Plan' : 'View run')}
        <ArrowUpRight />
      </Link>
    </Button>
  )
}
