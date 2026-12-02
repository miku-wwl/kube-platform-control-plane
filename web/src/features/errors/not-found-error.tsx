import { useNavigate, useRouter } from '@tanstack/react-router'
import { useI18n } from '@/context/language'
import { Button } from '@/components/ui/button'

export function NotFoundError() {
  const { t } = useI18n()
  const navigate = useNavigate()
  const { history } = useRouter()
  return (
    <div className='h-svh'>
      <div className='m-auto flex h-full w-full flex-col items-center justify-center gap-2'>
        <h1 className='text-[7rem] leading-tight font-bold'>404</h1>
        <span className='font-medium'>{t('Page not found')}</span>
        <p className='text-center text-muted-foreground'>
          {t('Choose a page from the Console navigation.')}
        </p>
        <div className='mt-6 flex gap-4'>
          <Button variant='outline' onClick={() => history.go(-1)}>
            {t('Go Back')}
          </Button>
          <Button onClick={() => navigate({ to: '/' })}>
            {t('Back to Home')}
          </Button>
        </div>
      </div>
    </div>
  )
}
