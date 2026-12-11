import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { api } from '@/api'
import { setBrand, type Brand } from './brand'

export const brandKeys = {
  public: ['brand', 'public'] as const,
}

export function usePublicBrandSync() {
  const query = useQuery({
    queryKey: brandKeys.public,
    queryFn: () => api.get<Brand>('/v1/public/brand'),
    staleTime: 5 * 60 * 1000,
  })
  useEffect(() => {
    if (query.data) setBrand(query.data)
  }, [query.data])
}
