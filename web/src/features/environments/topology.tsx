import { useLayoutEffect, useRef, useState } from 'react'
import { Box, GitBranch } from 'lucide-react'
import type { PlanGraph } from '@/domain/api'
import { useI18n } from '@/context/language'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Code, CodeBlock, EmptyState } from '@/components/console'

export function Topology({ graph }: { graph: PlanGraph }) {
  const { t } = useI18n()
  const canvas = useRef<HTMLDivElement>(null)
  const [lines, setLines] = useState<string[]>([])
  useLayoutEffect(() => {
    const element = canvas.current
    if (!element) return
    const cards = new Map(
      Array.from(element.querySelectorAll<HTMLElement>('[data-address]')).map(
        (card) => [card.dataset.address, card]
      )
    )
    const measure = () =>
      setLines(
        graph.edges.flatMap(({ from, to }) => {
          const a = cards.get(from)
          const b = cards.get(to)
          if (!a || !b) return []
          if (a.offsetLeft === b.offsetLeft) {
            const down = b.offsetTop > a.offsetTop
            const x = a.offsetLeft + a.offsetWidth / 2
            const y1 = a.offsetTop + (down ? a.offsetHeight : 0)
            const y2 = b.offsetTop + (down ? 0 : b.offsetHeight)
            return ['M ' + x + ' ' + y1 + ' V ' + y2]
          }
          const forward = b.offsetLeft > a.offsetLeft
          const x1 = a.offsetLeft + (forward ? a.offsetWidth : 0)
          const x2 = b.offsetLeft + (forward ? 0 : b.offsetWidth)
          const y1 = a.offsetTop + a.offsetHeight / 2
          const y2 = b.offsetTop + b.offsetHeight / 2
          const mid = (x1 + x2) / 2
          return [
            'M ' +
              x1 +
              ' ' +
              y1 +
              ' C ' +
              mid +
              ' ' +
              y1 +
              ' ' +
              mid +
              ' ' +
              y2 +
              ' ' +
              x2 +
              ' ' +
              y2,
          ]
        })
      )
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    for (const card of cards.values()) observer.observe(card)
    return () => observer.disconnect()
  }, [graph])
  const actions = [
    ['create', graph.summary.create],
    ['update', graph.summary.update],
    ['delete', graph.summary.delete],
    ['replace', graph.summary.replace],
    ['no-op', graph.summary.noOp],
  ] as const
  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap gap-2'>
        {actions.map(([label, count]) => (
          <Badge key={label} variant='secondary' className='capitalize'>
            {t(label)} {count}
          </Badge>
        ))}
      </div>
      {graph.nodes.length ? (
        <div
          ref={canvas}
          className='relative grid min-w-0 gap-5 xl:grid-cols-2'
        >
          <svg
            className='pointer-events-none absolute inset-0 size-full overflow-visible text-muted-foreground/60'
            aria-hidden='true'
          >
            {lines.map((path, index) => (
              <path
                d={path}
                key={index}
                stroke='currentColor'
                strokeWidth='1.5'
                fill='none'
              />
            ))}
          </svg>
          {graph.nodes.map((node) => (
            <Card
              key={node.address}
              data-address={node.address}
              className='z-10 min-w-0 gap-4'
            >
              <CardHeader>
                <CardTitle className='flex items-start gap-2 text-sm [overflow-wrap:anywhere]'>
                  <Box className='size-4 shrink-0 text-muted-foreground' />
                  {node.type}
                  <Badge
                    variant={
                      node.action === 'delete' ? 'destructive' : 'outline'
                    }
                    className='ms-auto capitalize'
                  >
                    {t(node.action)}
                  </Badge>
                </CardTitle>
                <CardDescription>
                  <Code>{node.address}</Code>
                </CardDescription>
              </CardHeader>
              {(node.before || node.after) && (
                <CardContent>
                  <details>
                    <summary className='cursor-pointer text-sm font-medium'>
                      {t('Before and after')}
                    </summary>
                    <div className='mt-3 grid min-w-0 gap-3 sm:grid-cols-2'>
                      {(
                        [
                          ['Before', node.before],
                          ['After', node.after],
                        ] as const
                      ).map(([key, value]) => (
                        <div key={key} className='min-w-0'>
                          <p className='mb-2 text-xs text-muted-foreground'>
                            {t(key)}
                          </p>
                          <CodeBlock label={t(key)}>
                            {value ? JSON.stringify(value, null, 2) : '—'}
                          </CodeBlock>
                        </div>
                      ))}
                    </div>
                  </details>
                </CardContent>
              )}
            </Card>
          ))}
        </div>
      ) : (
        <EmptyState title={t('No resource changes')} />
      )}
      {graph.edges.length > 0 && (
        <details className='rounded-md border p-3'>
          <summary className='flex cursor-pointer items-center gap-2 text-sm font-medium'>
            <GitBranch className='size-4' />
            {t('Plan dependencies')}
          </summary>
          <ul className='mt-2 space-y-1'>
            {graph.edges.map((edge) => (
              <li key={edge.from + '→' + edge.to}>
                <Code>{edge.from + ' → ' + edge.to}</Code>
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  )
}
