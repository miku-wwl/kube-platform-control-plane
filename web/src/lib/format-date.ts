export function formatDate(value?: string, locale = 'en', dateOnly = false) {
  if (!value) return '—'
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime()) || parsed.getUTCFullYear() < 1970)
    return '—'
  return new Intl.DateTimeFormat(locale, {
    dateStyle: 'medium',
    timeStyle: dateOnly ? undefined : 'short',
  }).format(parsed)
}
