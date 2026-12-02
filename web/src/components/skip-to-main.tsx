import { useI18n } from '@/context/language'

export function SkipToMain() {
  const { t } = useI18n()
  return (
    <a
      className='fixed start-4 z-999 -translate-y-52 bg-primary px-4 py-2 text-sm font-medium whitespace-nowrap text-primary-foreground opacity-95 shadow-sm transition hover:bg-primary/90 focus:translate-y-3 focus:transform focus-visible:ring-1 focus-visible:ring-ring'
      href='#main-content'
      onClick={(event) => {
        const main = document.getElementById('main-content')
        if (main) {
          event.preventDefault()
          main.focus()
        }
      }}
    >
      {t('Skip to main content')}
    </a>
  )
}
