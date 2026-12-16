import { useQuery } from '@tanstack/react-query'

import { api } from '@/api/client'
import { unwrap } from '@/api/errors'

/**
 * Which API build the frontend is talking to, in the footer: handy when
 * checking a deployment, out of the way otherwise.
 */
export function ApiVersion() {
  const version = useQuery({
    queryKey: ['version'],
    queryFn: () => unwrap(api.GET('/version')),
    staleTime: Infinity,
  })

  return (
    <p className="text-muted-foreground text-xs" data-testid="api-status">
      {version.isPending && 'Checking the API…'}
      {version.data &&
        `API ${version.data.version} (${version.data.commit}) running in ${version.data.environment}`}
      {version.isError && 'The API is not reachable.'}
    </p>
  )
}
