import { queryOptions } from '@tanstack/react-query'
import {
  envPath,
  request,
  type ClassDetail,
  type ClassInfo,
  type ClassTemplate,
  type Environment,
  type EnvironmentDetail,
  type PlanView,
  type TerraformRun,
} from './api'

export type EnvironmentIdentity = Pick<Environment, 'namespace' | 'name'>
export type ApiHealth = {
  status: string
  aiProvider: string
  artifactPreview: boolean
}

export const runPath = (namespace: string, name: string) =>
  '/api/terraform-runs/' +
  encodeURIComponent(namespace) +
  '/' +
  encodeURIComponent(name)
export const classPath = (name: string) =>
  '/api/classes/' + encodeURIComponent(name)
export const templatePath = (name: string) =>
  '/api/class-templates/' + encodeURIComponent(name)

const active = (environment: Environment) =>
  environment.deleting || !environment.ready

export const inventoryQuery = () =>
  queryOptions({
    queryKey: ['environments', 'inventory'],
    queryFn: ({ signal }) =>
      request<Environment[]>('/api/environments', { signal }),
    refetchInterval: (query) => (query.state.data?.some(active) ? 7000 : 16000),
  })

export const environmentQuery = ({ namespace, name }: EnvironmentIdentity) =>
  queryOptions({
    queryKey: ['environments', 'detail', namespace, name],
    queryFn: ({ signal }) =>
      request<EnvironmentDetail>(envPath({ namespace, name }), { signal }),
    refetchInterval: (query) =>
      query.state.data && active(query.state.data) ? 6000 : 16000,
  })

export const classesQuery = () =>
  queryOptions({
    queryKey: ['classes', 'inventory'],
    queryFn: ({ signal }) => request<ClassInfo[]>('/api/classes', { signal }),
    refetchInterval: 16000,
  })

export const classQuery = (name: string) =>
  queryOptions({
    queryKey: ['classes', 'detail', name],
    queryFn: ({ signal }) => request<ClassDetail>(classPath(name), { signal }),
  })

export const templatesQuery = () =>
  queryOptions({
    queryKey: ['templates'],
    queryFn: ({ signal }) =>
      request<ClassTemplate[]>('/api/class-templates', { signal }),
  })

export const healthQuery = () =>
  queryOptions({
    queryKey: ['health'],
    queryFn: ({ signal }) => request<ApiHealth>('/api/health', { signal }),
    refetchInterval: 15000,
  })

export const runQuery = (namespace: string, name: string) =>
  queryOptions({
    queryKey: ['runs', namespace, name],
    queryFn: ({ signal }) =>
      request<TerraformRun>(runPath(namespace, name), { signal }),
    refetchInterval: 8000,
  })

export const planQuery = (namespace: string, name: string) =>
  queryOptions({
    queryKey: ['plans', namespace, name],
    queryFn: ({ signal }) =>
      request<PlanView>(runPath(namespace, name) + '/plan', { signal }),
    refetchInterval: (query) => (query.state.data?.available ? false : 10000),
  })

export const mutationRequest = <T>(
  url: string,
  method: 'POST' | 'PUT' | 'DELETE',
  body: unknown
) => request<T>(url, { method, body: JSON.stringify(body) })
