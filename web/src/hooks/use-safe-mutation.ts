import { useRef } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'

export function useSafeMutation<Input, Output>(
  execute: (value: Input) => Promise<Output>,
  invalidate: readonly string[] = []
) {
  const client = useQueryClient()
  const pending = useRef(false)
  const mutation = useMutation({
    mutationFn: execute,
    retry: false,
    onSettled: async () => {
      await Promise.all(
        invalidate.map((prefix) =>
          client.invalidateQueries({ queryKey: [prefix] })
        )
      )
    },
  })

  async function submit(value: Input) {
    if (pending.current) return
    pending.current = true
    try {
      return await mutation.mutateAsync(value)
    } finally {
      pending.current = false
    }
  }

  return { ...mutation, submit }
}
